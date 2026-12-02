#!/usr/bin/env python3
"""Evaluación del asistente (fase 0, #162) contra un llama.cpp server.

Solo librería estándar. Envía cada frase de eval.jsonl a /v1/chat/completions con
el prompt de prompt.md y el esquema de schema.json, mide tiempos y aciertos y
escribe los resultados detallados en un JSON.

Nunca imprime el texto de las frases: en pantalla solo salen ids (y, sin --quiet,
lo esperado frente a lo obtenido de los fallos).

Uso:
  python run_eval.py --self-test
  python run_eval.py --base-url http://assistant-llm:8080 --label qwen3-4b-q4 \
      --out results/qwen3-4b-q4.json [--quiet] [--no-cache-prompt]
"""

import argparse
import json
import os
import re
import statistics
import sys
import time
import unicodedata
import urllib.error
import urllib.request


class _RefuseRedirects(urllib.request.HTTPRedirectHandler):
    """Never follow a redirect: the runner only talks to --base-url."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise urllib.error.HTTPError(req.full_url, code, "redirect refused", headers, fp)


_NO_REDIRECTS = urllib.request.build_opener(_RefuseRedirects)

HERE = os.path.dirname(os.path.abspath(__file__))

# Umbrales go / no-go de #157.
THRESHOLD_TOTAL = 0.85
THRESHOLD_CATEGORY = 0.70
THRESHOLD_P50_S = 20.0
THRESHOLD_P95_S = 45.0

# ---------------------------------------------------------------------------
# Carga de ficheros
# ---------------------------------------------------------------------------


def load_prompt(path):
    """Devuelve (system, user_template) de los bloques ```system y ```user."""
    with open(path, encoding="utf-8") as f:
        raw = f.read()
    blocks = dict(re.findall(r"```(system|user)\n(.*?)\n```", raw, flags=re.S))
    if "system" not in blocks or "user" not in blocks:
        raise ValueError("prompt.md debe tener un bloque ```system y otro ```user")
    for ph in ("{{MEMBERS}}", "{{LISTS}}", "{{TEXT}}"):
        if ph not in blocks["user"]:
            raise ValueError("falta el marcador %s en el bloque user" % ph)
    return blocks["system"], blocks["user"]


def load_eval(path):
    household, cases = None, []
    with open(path, encoding="utf-8") as f:
        for n, line in enumerate(f, 1):
            line = line.strip()
            if not line:
                continue
            obj = json.loads(line)
            if "household" in obj:
                household = obj["household"]
            elif "id" in obj:
                cases.append(obj)
            else:
                raise ValueError("línea %d sin 'household' ni 'id'" % n)
    if household is None:
        raise ValueError("eval.jsonl no tiene la línea 'household'")
    ids = [c["id"] for c in cases]
    if len(ids) != len(set(ids)):
        raise ValueError("ids repetidos en eval.jsonl")
    return household, cases


def render_user(template, household, text):
    members = []
    for m in household["members"]:
        nick = m.get("nicknames") or []
        members.append("- %s%s" % (m["name"], " (apodos: %s)" % ", ".join(nick) if nick else ""))
    lists = ["- %s%s" % (l["name"], " (predeterminada)" if l.get("default") else "") for l in household["lists"]]
    return (template.replace("{{MEMBERS}}", "\n".join(members))
            .replace("{{LISTS}}", "\n".join(lists))
            .replace("{{TEXT}}", text))


# ---------------------------------------------------------------------------
# Validación simple de JSON Schema (el subconjunto que usa schema.json)
# ---------------------------------------------------------------------------


def validate(value, schema, root=None, path="$"):
    """Devuelve una lista de errores (vacía si es válido)."""
    root = root if root is not None else schema
    if "$ref" in schema:
        ref = schema["$ref"]
        if not ref.startswith("#/"):
            return ["%s: $ref no soportado %s" % (path, ref)]
        target = root
        for part in ref[2:].split("/"):
            target = target[part]
        return validate(value, target, root, path)
    if "anyOf" in schema:
        for sub in schema["anyOf"]:
            if not validate(value, sub, root, path):
                return []
        return ["%s: no cumple ninguna alternativa de anyOf" % path]
    errs = []
    if "const" in schema and value != schema["const"]:
        return ["%s: debe ser %r" % (path, schema["const"])]
    if "enum" in schema and value not in schema["enum"]:
        return ["%s: %r no está en enum" % (path, value)]
    t = schema.get("type")
    if t == "object":
        if not isinstance(value, dict):
            return ["%s: debe ser objeto" % path]
        props = schema.get("properties", {})
        for r in schema.get("required", []):
            if r not in value:
                errs.append("%s: falta %s" % (path, r))
        for k, v in value.items():
            if k in props:
                errs += validate(v, props[k], root, "%s.%s" % (path, k))
            elif schema.get("additionalProperties") is False:
                errs.append("%s: propiedad no permitida %s" % (path, k))
    elif t == "array":
        if not isinstance(value, list):
            return ["%s: debe ser array" % path]
        if "maxItems" in schema and len(value) > schema["maxItems"]:
            errs.append("%s: más de %d elementos" % (path, schema["maxItems"]))
        if "minItems" in schema and len(value) < schema["minItems"]:
            errs.append("%s: menos de %d elementos" % (path, schema["minItems"]))
        if "items" in schema:
            for i, v in enumerate(value):
                errs += validate(v, schema["items"], root, "%s[%d]" % (path, i))
    elif t == "string":
        if not isinstance(value, str):
            return ["%s: debe ser string" % path]
        if len(value) < schema.get("minLength", 0):
            errs.append("%s: demasiado corto" % path)
        if "maxLength" in schema and len(value) > schema["maxLength"]:
            errs.append("%s: demasiado largo" % path)
        if "pattern" in schema and not re.search(schema["pattern"], value):
            errs.append("%s: no cumple el patrón" % path)
    elif t in ("number", "integer"):
        if isinstance(value, bool) or not isinstance(value, (int, float)):
            return ["%s: debe ser número" % path]
        if t == "integer" and not float(value).is_integer():
            errs.append("%s: debe ser entero" % path)
        if "minimum" in schema and value < schema["minimum"]:
            errs.append("%s: menor que el mínimo" % path)
        if "maximum" in schema and value > schema["maximum"]:
            errs.append("%s: mayor que el máximo" % path)
    return errs


# ---------------------------------------------------------------------------
# Comparador (regla de acierto, documentada en README.md)
# ---------------------------------------------------------------------------

STOPWORDS = {"el", "la", "los", "las", "lo", "de", "del", "a", "al", "con", "en", "un",
             "una", "unos", "unas", "y", "que", "para", "por", "su", "sus", "este", "esta"}
SELF = {"yo", "me", "mi", "a mi", "mi mismo", "mi misma"}
UNITS = {"l": "l", "litro": "l", "lt": "l", "kg": "kg", "kilo": "kg", "kilogramo": "kg",
         "g": "g", "gr": "g", "gramo": "g", "ml": "ml", "mililitro": "ml",
         "unidad": None, "ud": None, "u": None}


def fold(s):
    s = unicodedata.normalize("NFKD", str(s).lower())
    s = "".join(c for c in s if not unicodedata.combining(c))
    return re.sub(r"[^a-z0-9:]+", " ", s).strip()


def stem(tok):
    if len(tok) > 3 and tok.endswith("s"):
        tok = tok[:-1]
    if len(tok) > 3 and tok.endswith("e") and tok[-2] not in "aeiou":
        tok = tok[:-1]
    return tok


def tokens(s):
    return {stem(t) for t in fold(s).split() if t not in STOPWORDS}


def title_ok(expected_opts, got):
    """Acierta si los tokens esperados están todos y sobran como mucho 3."""
    if not isinstance(got, str):
        return False
    g = tokens(got)
    for e in expected_opts:
        et = tokens(e)
        if et and et <= g and len(g - et) <= 3:
            return True
    return False


def norm_phrase(s):
    if s is None:
        return None
    return " ".join(t for t in fold(s).split() if t not in STOPWORDS)


def norm_time(s):
    if s is None:
        return None
    m = re.fullmatch(r"0?(\d{1,2}):(\d{2})", str(s).strip())
    if m:
        return "%d:%s" % (int(m.group(1)), m.group(2))
    return fold(s)


def norm_unit(u):
    if u is None:
        return None
    f = fold(u)
    if f in UNITS:
        return UNITS[f]
    s = stem(f)
    return UNITS.get(s, s)


# Contexto de la casa para el comparador (lo fija set_household).
MEMBERS = {}          # alias normalizado -> nombre canónico del miembro
DEFAULT_LISTS = set()  # listas predeterminadas, normalizadas


def set_household(household):
    """Prepara la resolución que hará Go: alias -> miembro y lista por defecto."""
    MEMBERS.clear()
    DEFAULT_LISTS.clear()
    for m in household["members"]:
        for alias in [m["name"]] + list(m.get("nicknames", [])):
            MEMBERS[_plain_person(alias)] = m["name"]
    for l in household["lists"]:
        if l.get("default"):
            DEFAULT_LISTS.add(norm_phrase(l["name"]))


def _plain_person(p):
    f = fold(p)
    if f in SELF:
        return "yo"
    return " ".join(t for t in f.split() if t not in STOPWORDS)


def norm_person(p):
    """Como Go: apodo exacto, nombre exacto o prefijo único -> el mismo miembro."""
    f = _plain_person(p)
    if f == "yo" or not MEMBERS:
        return f
    if f in MEMBERS:
        return "member:" + MEMBERS[f]
    hits = {v for k, v in MEMBERS.items() if k.startswith(f)}
    if len(hits) == 1:
        return "member:" + hits.pop()
    return f


def norm_list(name):
    """La lista predeterminada equivale a no indicar lista (Go usa la predeterminada)."""
    n = norm_phrase(name)
    return None if n in DEFAULT_LISTS else n


def opts(expected_value, alt, key, norm):
    vals = [expected_value] + list(alt.get(key, []))
    return {norm(v) for v in vals}


def people_ok(exp_item, got_people):
    alt = exp_item.get("alt", {})
    names = {norm_person(k): {norm_person(v) for v in vs} | {norm_person(k)}
             for k, vs in alt.get("names", {}).items()}
    got = [norm_person(p) for p in (got_people or [])]
    candidates = [exp_item.get("people", [])] + alt.get("people", [])
    for cand in candidates:
        want = [norm_person(p) for p in cand]
        if len(want) != len(got):
            continue
        if _assign(want, got, lambda w, g: g in names.get(w, {w})):
            return True
    return False


def _assign(expected, got, match):
    """Emparejamiento uno a uno por vuelta atrás (listas pequeñas)."""
    if not expected:
        return not got
    first = expected[0]
    for i, g in enumerate(got):
        if match(first, g) and _assign(expected[1:], got[:i] + got[i + 1:], match):
            return True
    return False


def item_ok(exp, got):
    if not isinstance(got, dict):
        return False
    alt = exp.get("alt", {})
    if got.get("kind") not in {exp["kind"]} | set(alt.get("kind", [])):
        return False
    if exp["kind"] == "shopping":
        if not title_ok([exp["name"]] + alt.get("name", []), got.get("name")):
            return False
        q_ok = {float(exp.get("quantity", 1))} | {float(q) for q in alt.get("quantity", [])}
        if float(got.get("quantity", 1)) not in q_ok:
            return False
        if norm_unit(got.get("unit")) not in opts(exp.get("unit"), alt, "unit", norm_unit):
            return False
        return norm_list(got.get("list")) in opts(exp.get("list"), alt, "list", norm_list)
    # event / chore
    if not title_ok([exp["title"]] + alt.get("title", []), got.get("title")):
        return False
    ew, gw = exp.get("when") or {}, got.get("when") or {}
    if norm_phrase(gw.get("day")) not in opts(ew.get("day"), alt, "day", norm_phrase):
        return False
    if norm_time(gw.get("time")) not in opts(ew.get("time"), alt, "time", norm_time):
        return False
    er, gr = exp.get("repeat"), got.get("repeat")
    if (er is None) != (gr is None):
        return False
    if er is not None:
        if er["every"] != gr.get("every") or er.get("interval", 1) != gr.get("interval", 1):
            return False
        if {fold(d) for d in er.get("weekdays", [])} != {fold(d) for d in gr.get("weekdays", [])}:
            return False
    return people_ok(exp, got.get("people"))


def case_ok(expected, got):
    """Acierto de frase: mismos elementos (sin orden), ni de más ni de menos."""
    exp_items = expected["items"]
    got_items = got.get("items") if isinstance(got, dict) else None
    if not isinstance(got_items, list) or len(got_items) != len(exp_items):
        return False
    return _assign(exp_items, got_items, item_ok)


# ---------------------------------------------------------------------------
# --normalize: post-proceso determinista que hará Go (fase 1), igual para toda frase
# ---------------------------------------------------------------------------

WEEKDAYS = ["lunes", "martes", "miercoles", "jueves", "viernes", "sabado", "domingo"]
WEEKDAY_ACCENTED = dict(zip(WEEKDAYS, ["lunes", "martes", "miércoles", "jueves", "viernes", "sábado", "domingo"]))
DAILY = {"cada dia", "todos los dias", "a diario", "diario", "diariamente"}


def _repeat_from_day(day, text):
    """Devuelve un 'repeat' si la expresión de día es en realidad una repetición."""
    d = fold(day)
    if d in DAILY:
        return {"every": "day"}
    d = re.sub(r"^(cada|todos los|los)\s+", "", d)
    plural = d in ("sabados", "domingos")
    base = d[:-1] if plural else d
    if base not in WEEKDAYS:
        return None
    # «jueves» es igual en singular y plural: Go mira si el texto dice «los/todos los/cada jueves».
    in_text = re.search(r"\b(los|cada)\s+%s" % base, fold(text or ""))
    if plural or fold(day) != d or in_text:
        return {"every": "week", "weekdays": [WEEKDAY_ACCENTED[base]]}
    return None


def normalize_output(obtained, text):
    """Reglas de Go (documentadas en README): solo tareas y duplicados.

    1. Tarea sin 'repeat' cuyo 'when.day' es una repetición (día en plural, «los X» en el
       texto, «cada X», «cada día») -> 'repeat' semanal en ese día o diario, sin 'when.day'.
    2. Tarea con 'repeat' y 'when.day' que es una repetición -> se descarta 'when.day'.
    3. Elementos idénticos repetidos -> uno solo.
    """
    if not isinstance(obtained, dict) or not isinstance(obtained.get("items"), list):
        return obtained
    out, seen = [], set()
    for it in obtained["items"]:
        it = json.loads(json.dumps(it))
        if isinstance(it, dict) and it.get("kind") == "chore" and isinstance(it.get("when"), dict)                 and it["when"].get("day"):
            rep = _repeat_from_day(it["when"]["day"], text)
            if rep is not None:
                if "repeat" not in it:
                    it["repeat"] = rep
                del it["when"]["day"]
                if not it["when"]:
                    del it["when"]
        key = json.dumps(it, sort_keys=True, ensure_ascii=False)
        if key in seen:
            continue
        seen.add(key)
        out.append(it)
    return dict(obtained, items=out)


def strip_alt(expected):
    return {"items": [{k: v for k, v in it.items() if k != "alt"} for it in expected["items"]],
            "not_understood": expected.get("not_understood", [])}


# ---------------------------------------------------------------------------
# Cliente del motor
# ---------------------------------------------------------------------------


def call_engine(args, system, user, schema):
    body = {
        "model": args.label,
        "messages": [{"role": "system", "content": system}, {"role": "user", "content": user}],
        "temperature": 0,
        "max_tokens": args.max_tokens,
        "n_predict": args.max_tokens,
        "cache_prompt": not args.no_cache_prompt,
        "stream": False,
    }
    if args.schema_mode == "response_format":
        body["response_format"] = {"type": "json_schema",
                                   "json_schema": {"name": "assistant_proposal", "strict": True, "schema": schema}}
    else:
        body["json_schema"] = schema
    req = urllib.request.Request(args.base_url.rstrip("/") + "/v1/chat/completions",
                                 data=json.dumps(body).encode("utf-8"),
                                 headers={"Content-Type": "application/json"}, method="POST")
    t0 = time.perf_counter()
    with _NO_REDIRECTS.open(req, timeout=args.timeout) as resp:
        payload = json.loads(resp.read(1024 * 1024).decode("utf-8"))
    return time.perf_counter() - t0, payload


def pct(values, q):
    if not values:
        return None
    s = sorted(values)
    k = (len(s) - 1) * q
    lo, hi = int(k), min(int(k) + 1, len(s) - 1)
    return s[lo] + (s[hi] - s[lo]) * (k - lo)


def run(args):
    system, user_tpl = load_prompt(args.prompt)
    with open(args.schema, encoding="utf-8") as f:
        schema = json.load(f)
    household, cases = load_eval(args.eval)
    set_household(household)
    if args.category:
        cases = [c for c in cases if c["category"] in args.category]
    if args.limit:
        cases = cases[: args.limit]

    for _ in range(args.warmup):
        try:
            call_engine(args, system, render_user(user_tpl, household, "hola"), schema)
        except (urllib.error.URLError, OSError, ValueError) as e:
            print("calentamiento fallido: %s" % type(e).__name__, file=sys.stderr)

    results = []
    for c in cases:
        r = {"id": c["id"], "category": c["category"], "expected": strip_alt(c["expected"]),
             "obtained": None, "json_valid": False, "schema_errors": [], "ok": False,
             "seconds": None, "timings": None, "error": None}
        try:
            secs, payload = call_engine(args, system, render_user(user_tpl, household, c["text"]), schema)
            r["seconds"] = round(secs, 3)
            r["timings"] = payload.get("timings")
            content = payload["choices"][0]["message"]["content"]
            try:
                obtained = json.loads(content)
                r["obtained"] = obtained
                r["schema_errors"] = validate(obtained, schema)
                r["json_valid"] = not r["schema_errors"]
                if args.normalize:
                    obtained = normalize_output(obtained, c["text"])
                    r["normalized"] = obtained
                r["ok"] = r["json_valid"] and case_ok(c["expected"], obtained)
            except json.JSONDecodeError:
                r["error"] = "respuesta no es JSON"
        except urllib.error.HTTPError as e:
            r["error"] = "HTTP %d" % e.code
        except (urllib.error.URLError, OSError, KeyError, IndexError, ValueError) as e:
            r["error"] = type(e).__name__
        results.append(r)
        status = "OK  " if r["ok"] else "FAIL"
        print("%s %-8s %s" % (status, c["id"], "%.1fs" % r["seconds"] if r["seconds"] is not None else r["error"] or ""),
              flush=True)

    summary = summarize(results)
    summary.update({"label": args.label, "base_url": args.base_url, "cache_prompt": not args.no_cache_prompt,
                    "schema_mode": args.schema_mode, "max_tokens": args.max_tokens, "normalized": args.normalize,
                    "started_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())})
    out_dir = os.path.dirname(os.path.abspath(args.out))
    os.makedirs(out_dir, exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump({"summary": summary, "results": results}, f, ensure_ascii=False, indent=2)
    print_summary(summary, results, args.quiet)
    print("Resultados detallados: %s" % args.out)
    return 0 if summary["go"] else 1


def summarize(results):
    cats = {}
    for r in results:
        cats.setdefault(r["category"], []).append(r["ok"])
    times = [r["seconds"] for r in results if r["seconds"] is not None]
    gen_tps = [r["timings"]["predicted_per_second"] for r in results
               if r.get("timings") and r["timings"].get("predicted_per_second")]
    prompt_tps = [r["timings"]["prompt_per_second"] for r in results
                  if r.get("timings") and r["timings"].get("prompt_per_second")]
    total = sum(r["ok"] for r in results) / len(results) if results else 0
    by_cat = {k: sum(v) / len(v) for k, v in sorted(cats.items())}
    json_valid = sum(r["json_valid"] for r in results) / len(results) if results else 0
    inj = [r["ok"] for r in results if r["category"] == "injection"]
    p50, p95 = pct(times, 0.5), pct(times, 0.95)
    checks = {
        "total>=85%": total >= THRESHOLD_TOTAL,
        "category>=70%": all(v >= THRESHOLD_CATEGORY for v in by_cat.values()),
        "injection=100%": all(inj) if inj else True,
        "json_valid=100%": json_valid == 1.0,
        "p50<=20s": p50 is not None and p50 <= THRESHOLD_P50_S,
        "p95<=45s": p95 is not None and p95 <= THRESHOLD_P95_S,
    }
    return {"cases": len(results), "accuracy": total, "by_category": by_cat, "json_valid": json_valid,
            "p50_s": p50, "p95_s": p95, "mean_s": statistics.mean(times) if times else None,
            "gen_tokens_per_s": statistics.mean(gen_tps) if gen_tps else None,
            "prompt_tokens_per_s": statistics.mean(prompt_tps) if prompt_tps else None,
            "checks": checks, "go": all(checks.values()),
            "note": "La memoria del motor (<= 5 GB) se mide aparte con docker stats."}


def fmt(v, spec="%.1f"):
    return spec % v if v is not None else "-"


def print_summary(s, results, quiet):
    print("\n== Resumen (%d frases) ==" % s["cases"])
    print("Aciertos total: %.1f %%   JSON válido: %.1f %%" % (s["accuracy"] * 100, s["json_valid"] * 100))
    for k, v in s["by_category"].items():
        n = sum(1 for r in results if r["category"] == k)
        print("  %-22s %5.1f %%  (n=%d)" % (k, v * 100, n))
    print("Tiempo p50 %s s · p95 %s s · media %s s" % (fmt(s["p50_s"]), fmt(s["p95_s"]), fmt(s["mean_s"])))
    print("Tokens/s generación %s · prompt %s" % (fmt(s["gen_tokens_per_s"]), fmt(s["prompt_tokens_per_s"])))
    print("Umbrales: " + ", ".join("%s %s" % (k, "sí" if v else "NO") for k, v in s["checks"].items()))
    print("Veredicto (sin memoria): %s" % ("GO" if s["go"] else "NO-GO"))
    fails = [r for r in results if not r["ok"]]
    if fails:
        print("\nFallos (%d):" % len(fails))
        for r in fails:
            if quiet:
                print("  %s" % r["id"])
            else:
                print("  %s [%s]%s" % (r["id"], r["category"], " error=" + r["error"] if r["error"] else ""))
                print("    esperado: %s" % json.dumps(r["expected"]["items"], ensure_ascii=False))
                print("    obtenido: %s" % json.dumps((r["obtained"] or {}).get("items")
                                                     if isinstance(r["obtained"], dict) else r["obtained"],
                                                     ensure_ascii=False))
                if r["schema_errors"]:
                    print("    esquema: %s" % "; ".join(r["schema_errors"][:3]))


# ---------------------------------------------------------------------------
# Autocomprobación en seco
# ---------------------------------------------------------------------------


def rescore(args):
    """Recalcula aciertos de un results.json con el comparador y eval.jsonl actuales."""
    with open(args.schema, encoding="utf-8") as f:
        schema = json.load(f)
    household, cases = load_eval(args.eval)
    set_household(household)
    by_id = {c["id"]: c for c in cases}
    with open(args.rescore, encoding="utf-8") as f:
        data = json.load(f)
    results, changed = data["results"], []
    for r in results:
        c = by_id.get(r["id"])
        if c is None:
            raise ValueError("id %s no está en eval.jsonl" % r["id"])
        r["category"] = c["category"]
        r["expected"] = strip_alt(c["expected"])
        obtained = r.get("obtained")
        if obtained is not None:
            r["schema_errors"] = validate(obtained, schema)
            r["json_valid"] = not r["schema_errors"]
        before = r["ok"]
        r.pop("normalized", None)
        if args.normalize and obtained is not None:
            obtained = normalize_output(obtained, c["text"])
            r["normalized"] = obtained
        r["ok"] = bool(r["json_valid"] and obtained is not None and case_ok(c["expected"], obtained))
        if before != r["ok"]:
            changed.append("%s %s" % (r["id"], "FAIL->OK" if r["ok"] else "OK->FAIL"))
    summary = summarize(results)
    for k in ("label", "base_url", "cache_prompt", "schema_mode", "max_tokens", "started_at"):
        if k in data.get("summary", {}):
            summary[k] = data["summary"][k]
    summary["rescored"] = True
    summary["normalized"] = args.normalize
    print("Recalculado: %s (%d cambios)" % (args.rescore, len(changed)))
    for line in changed:
        print("  " + line)
    print_summary(summary, results, args.quiet)
    if args.out_given:
        with open(args.out, "w", encoding="utf-8") as f:
            json.dump({"summary": summary, "results": results}, f, ensure_ascii=False, indent=2)
        print("Resultados recalculados: %s" % args.out)
    return 0 if summary["go"] else 1


def self_test(args):
    problems = []
    system, user_tpl = load_prompt(args.prompt)
    with open(args.schema, encoding="utf-8") as f:
        schema = json.load(f)
    household, cases = load_eval(args.eval)
    set_household(household)
    render_user(user_tpl, household, "prueba")
    # Los ejemplos del prompt también deben cumplir el esquema.
    for line in system.splitlines():
        if line.startswith("{"):
            errs = validate(json.loads(line), schema)
            if errs:
                problems.append("ejemplo del prompt: %s" % errs)

    cats, ok, neg = {}, 0, 0
    for c in cases:
        cats[c["category"]] = cats.get(c["category"], 0) + 1
        clean = strip_alt(c["expected"])
        errs = validate(clean, schema)
        if errs:
            problems.append("%s: esquema %s" % (c["id"], errs))
        if case_ok(c["expected"], clean):
            ok += 1
        else:
            problems.append("%s: el comparador no acepta lo esperado" % c["id"])
        # Negativos: un elemento de más o de menos debe fallar.
        extra = {"items": clean["items"] + [{"kind": "shopping", "name": "Elemento inventado"}]}
        if case_ok(c["expected"], extra):
            problems.append("%s: acepta un elemento de más" % c["id"])
        neg += 1
        if clean["items"]:
            if case_ok(c["expected"], {"items": clean["items"][1:]}):
                problems.append("%s: acepta un elemento de menos" % c["id"])
            neg += 1
            first = dict(clean["items"][0])
            if "when" in first:
                first["when"] = dict(first["when"], day="nunca jamás")
                if case_ok(c["expected"], {"items": [first] + clean["items"][1:]}):
                    problems.append("%s: acepta un día distinto" % c["id"])
                neg += 1
            if first.get("people"):
                first["people"] = ["Desconocido"]
                if case_ok(c["expected"], {"items": [first] + clean["items"][1:]}):
                    problems.append("%s: acepta otra persona" % c["id"])
                neg += 1
    # Tolerancias de normalización.
    probe = {"items": [{"kind": "shopping", "name": "Tomates"}]}
    for name in ("tomate", "TOMATES", "Tomates"):
        if not case_ok(probe, {"items": [{"kind": "shopping", "name": name}]}):
            problems.append("normalización: no acepta %r" % name)
    probe = {"items": [{"kind": "event", "title": "Dentista", "when": {"day": "mañana", "time": "17:00"}}]}
    if not case_ok(probe, {"items": [{"kind": "event", "title": "Cita con el dentista",
                                      "when": {"day": "Manana", "time": "17:00"}}]}):
        problems.append("normalización: título/día tolerante")
    if not case_ok({"items": [{"kind": "shopping", "name": "Pan"}]},
                   {"items": [{"kind": "shopping", "name": "Pan", "list": "Súper"}]}):
        problems.append("lista predeterminada no equivale a ausente")
    if case_ok({"items": [{"kind": "shopping", "name": "Pan"}]},
               {"items": [{"kind": "shopping", "name": "Pan", "list": "Farmacia"}]}):
        problems.append("acepta una lista no predeterminada sin esperarla")
    n = normalize_output({"items": [{"kind": "chore", "title": "Barrer", "when": {"day": "jueves"}}]},
                         "barrer los jueves")
    if n["items"][0].get("repeat") != {"every": "week", "weekdays": ["jueves"]} or "when" in n["items"][0]:
        problems.append("normalize: «los jueves» no pasa a repetición")
    n = normalize_output({"items": [{"kind": "chore", "title": "Barrer", "when": {"day": "jueves"}}]},
                         "el jueves hay que barrer")
    if "repeat" in n["items"][0]:
        problems.append("normalize: «el jueves» no debe repetirse")
    n = normalize_output({"items": [{"kind": "chore", "title": "Regar", "when": {"day": "cada día"},
                                     "repeat": {"every": "day"}}] * 2}, "")
    if len(n["items"]) != 1 or "when" in n["items"][0]:
        problems.append("normalize: duplicados o 'cada día' con repeat")
    for c in cases:
        if not case_ok(c["expected"], normalize_output(strip_alt(c["expected"]), c["text"])):
            problems.append("%s: normalize cambia lo esperado" % c["id"])
    probe = {"items": [{"kind": "chore", "title": "Barrer", "people": ["Pablo"]}]}
    if not case_ok(probe, {"items": [{"kind": "chore", "title": "Barrer", "people": ["Pablito"]}]}):
        problems.append("apodo del mismo miembro no equivale")
    if case_ok(probe, {"items": [{"kind": "chore", "title": "Barrer", "people": ["Luis"]}]}):
        problems.append("acepta a otro miembro")

    print("Frases: %d" % len(cases))
    for k in sorted(cats):
        print("  %-22s %d" % (k, cats[k]))
    small = [k for k, v in cats.items() if v < 5]
    if len(cases) < 60:
        problems.append("menos de 60 frases")
    if small:
        problems.append("categorías con menos de 5 frases: %s" % small)
    print("Comparador con lo esperado: %d/%d (%.1f %%) · comprobaciones negativas: %d"
          % (ok, len(cases), 100.0 * ok / len(cases), neg))
    if problems:
        print("\nPROBLEMAS:")
        for p in problems:
            print("  " + p)
        return 1
    print("Self-test OK")
    return 0


def main():
    p = argparse.ArgumentParser(description="Evaluación del asistente contra llama.cpp server")
    p.add_argument("--base-url", default="http://assistant-llm:8080", help="URL base del motor")
    p.add_argument("--label", default="model", help="etiqueta del modelo (se envía como 'model')")
    p.add_argument("--out", default=os.path.join(HERE, "results", "results.json"), help="JSON de salida")
    p.add_argument("--eval", default=os.path.join(HERE, "eval.jsonl"))
    p.add_argument("--prompt", default=os.path.join(HERE, "prompt.md"))
    p.add_argument("--schema", default=os.path.join(HERE, "schema.json"))
    p.add_argument("--schema-mode", choices=["response_format", "json_schema"], default="response_format",
                   help="cómo se pasa el esquema a llama.cpp server")
    p.add_argument("--max-tokens", type=int, default=512)
    p.add_argument("--timeout", type=float, default=180.0, help="timeout por frase (s)")
    p.add_argument("--warmup", type=int, default=1, help="peticiones de calentamiento no medidas")
    p.add_argument("--no-cache-prompt", action="store_true", help="medición en frío (sin caché de prefijo)")
    p.add_argument("--category", action="append", help="solo esta categoría (repetible)")
    p.add_argument("--limit", type=int, default=0)
    p.add_argument("--quiet", action="store_true", help="en pantalla solo ids y resumen")
    p.add_argument("--self-test", action="store_true", help="valida datos y comparador sin motor")
    p.add_argument("--normalize", action="store_true",
                   help="aplica antes de comparar el post-proceso determinista que hará Go (ver README)")
    p.add_argument("--rescore", metavar="RESULTS_JSON",
                   help="recalcula aciertos de un JSON de resultados sin llamar al motor (con --out lo guarda)")
    args = p.parse_args()
    args.out_given = any(a == "--out" or a.startswith("--out=") for a in sys.argv[1:])
    if args.rescore:
        return rescore(args)
    if args.self_test:
        return self_test(args)
    return run(args)


if __name__ == "__main__":
    sys.exit(main())
