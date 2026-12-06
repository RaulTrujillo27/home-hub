//go:build assistanteval

// Command assistant-eval measures the assistant against a real llama.cpp
// server (#163): it sends every sentence of the phase 1 evaluation set with
// the production prompt and schema, applies the whole Go pipeline
// (validation, normalization, said-time rule, dates, people, lists) and
// prints the accuracy, per category, valid JSON and p50/p95. It is outside
// the CI (build tag assistanteval). On screen it prints only sentence ids;
// the detail goes to the -out file. See README.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant"
	"github.com/raultrujillo27/home-hub/server/internal/modules/assistant/evalset"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "assistant-eval:", err)
		os.Exit(2)
	}
}

type categories []string

func (c *categories) String() string     { return strings.Join(*c, ",") }
func (c *categories) Set(v string) error { *c = append(*c, v); return nil }

func run() error {
	var cats categories
	baseURL := flag.String("url", "", "engine base URL, e.g. http://assistant-llm:8080 (required)")
	label := flag.String("label", "assistant", "label of the run (model and quantization)")
	out := flag.String("out", "results/assistant-eval.json", "detailed results file")
	timeout := flag.Duration("timeout", assistant.DefaultTimeout, "time per sentence")
	limit := flag.Int("limit", 0, "only the first N sentences (0 = all)")
	warmup := flag.Int("warmup", 1, "warm-up requests before measuring (caches the prompt prefix)")
	flag.Var(&cats, "category", "only this category (repeatable)")
	flag.Parse()
	if *baseURL == "" {
		return errors.New("-url is required")
	}
	set, err := evalset.Load()
	if err != nil {
		return err
	}
	h, now, err := set.Context()
	if err != nil {
		return err
	}
	cases := set.Cases
	if len(cats) > 0 {
		cases = slices.DeleteFunc(slices.Clone(cases), func(c evalset.Case) bool { return !slices.Contains(cats, c.Category) })
	}
	if *limit > 0 && *limit < len(cases) {
		cases = cases[:*limit]
	}
	engine, err := assistant.NewEngine(*baseURL)
	if err != nil {
		return err
	}
	for range *warmup {
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		if _, err := engine.Complete(ctx, assistant.SystemPrompt(), assistant.RenderUser(h, "hola")); err != nil {
			fmt.Fprintln(os.Stderr, "warm-up failed:", err)
		}
		cancel()
	}

	results := make([]evalset.Result, 0, len(cases))
	for _, c := range cases {
		r := evalset.Result{ID: c.ID, Category: c.Category}
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		start := time.Now()
		content, err := engine.Complete(ctx, assistant.SystemPrompt(), assistant.RenderUser(h, c.Text))
		r.Seconds = time.Since(start).Seconds()
		cancel()
		if err != nil {
			r.Error = err.Error()
		} else {
			if json.Valid([]byte(content)) {
				r.Obtained = json.RawMessage(content)
			}
			r.JSONValid = assistant.ValidOutput(content)
			p := assistant.BuildProposal(content, c.Text, h, now)
			r.Proposal = &p
			r.OK = r.JSONValid && set.Match(c.Expected, p.Items)
		}
		results = append(results, r)
		status := "FAIL"
		if r.OK {
			status = "OK  "
		}
		detail := fmt.Sprintf("%.1fs", r.Seconds)
		if r.Error != "" {
			detail = r.Error
		}
		fmt.Printf("%s %-12s %s\n", status, c.ID, detail)
	}

	s := evalset.Summarize(results)
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(map[string]any{
		"label": *label, "base_url": *baseURL, "started_at": time.Now().UTC().Format(time.RFC3339),
		"summary": s, "results": results,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		return err
	}
	printSummary(s, results)
	fmt.Println("Resultados detallados:", *out)
	if !s.Go {
		os.Exit(1)
	}
	return nil
}

func printSummary(s evalset.Summary, results []evalset.Result) {
	fmt.Printf("\n== Resumen (%d frases) ==\n", s.Cases)
	fmt.Printf("Aciertos total: %.1f %%   JSON válido: %.1f %%\n", s.Accuracy*100, s.JSONValid*100)
	for _, cat := range evalset.Categories {
		v, ok := s.ByCategory[cat]
		if !ok {
			continue
		}
		n := 0
		for _, r := range results {
			if r.Category == cat {
				n++
			}
		}
		fmt.Printf("  %-22s %5.1f %%  (n=%d)\n", cat, v*100, n)
	}
	fmt.Printf("Tiempo p50 %.1f s · p95 %.1f s\n", s.P50, s.P95)
	var checks []string
	for _, k := range []string{"total>=85%", "category>=70%", "injection=100%", "json_valid=100%", "p50<=20s", "p95<=45s"} {
		v := "NO"
		if s.Checks[k] {
			v = "sí"
		}
		checks = append(checks, k+" "+v)
	}
	fmt.Println("Umbrales:", strings.Join(checks, ", "))
	verdict := "NO-GO"
	if s.Go {
		verdict = "GO"
	}
	fmt.Println("Veredicto (sin memoria):", verdict)
	var fails []string
	for _, r := range results {
		if !r.OK {
			fails = append(fails, r.ID)
		}
	}
	if len(fails) > 0 {
		fmt.Printf("\nFallos (%d): %s\n", len(fails), strings.Join(fails, " "))
	}
}
