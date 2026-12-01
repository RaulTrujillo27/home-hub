import { useState } from "react";
import { Link, useMatchRoute } from "@tanstack/react-router";
import { Sheet } from "../../ui/Sheet";
import type { HubModule } from "../../modules/contract";

const item =
  "flex min-h-14 min-w-16 flex-1 flex-col items-center justify-center gap-0.5 rounded-xl px-2 text-xs font-medium text-slate-600 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 aria-[current=page]:bg-brand-600/10 aria-[current=page]:text-brand-700";

function Entry({ icon, label }: { icon: string; label: string }) {
  return (
    <>
      <span aria-hidden="true" className="text-xl leading-none">
        {icon}
      </span>
      <span className="max-w-20 truncate">{label}</span>
    </>
  );
}

const MAX_SLOTS = 5;
const VISIBLE_WITH_MORE = 3;

const sheetItem =
  "flex min-h-16 flex-col items-center justify-center gap-0.5 rounded-xl px-1 text-xs font-medium text-slate-700 outline-none focus-visible:ring-2 focus-visible:ring-brand-600 active:bg-slate-100 aria-[current=page]:bg-brand-600/10 aria-[current=page]:text-brand-700";

/**
 * Bottom bar with at most 5 slots (never scrolls sideways): panel, the household's
 * active modules and its settings ("La casa"). When they don't fit, the first 3
 * modules stay and the rest, plus "La casa", go into a "Más" sheet.
 */
export function HouseholdNav({
  householdId,
  modules,
}: {
  householdId: string;
  modules: HubModule[];
}) {
  const params = { householdId };
  const [moreOpen, setMoreOpen] = useState(false);
  const matchRoute = useMatchRoute();
  const fits = modules.length + 2 <= MAX_SLOTS;
  const shown = fits ? modules : modules.slice(0, VISIBLE_WITH_MORE);
  const hidden = fits ? [] : modules.slice(VISIBLE_WITH_MORE);
  const moreActive =
    !fits &&
    (Boolean(matchRoute({ to: "/h/$householdId/casa", params, fuzzy: true })) ||
      hidden.some((m) =>
        Boolean(
          matchRoute({
            to: "/h/$householdId/$moduleId",
            params: { householdId, moduleId: m.id },
            fuzzy: true,
          }),
        ),
      ));

  return (
    <>
      <nav
        aria-label="Secciones de la casa"
        className="fixed inset-x-0 bottom-0 z-20 border-t border-slate-200 bg-white pb-[env(safe-area-inset-bottom)]"
      >
        <div className="mx-auto flex max-w-md gap-1 px-2 py-1">
          <Link
            to="/h/$householdId"
            params={params}
            activeOptions={{ exact: true }}
            aria-label="Panel"
            className={item}
          >
            <Entry icon="🏠" label="Panel" />
          </Link>
          {shown.map((m) => (
            <Link
              key={m.id}
              to="/h/$householdId/$moduleId"
              params={{ householdId, moduleId: m.id }}
              aria-label={m.name}
              className={item}
            >
              <Entry icon={m.icon} label={m.name} />
            </Link>
          ))}
          {fits ? (
            <Link
              to="/h/$householdId/casa"
              params={params}
              aria-label="La casa"
              className={item}
            >
              <Entry icon="⚙️" label="La casa" />
            </Link>
          ) : (
            <button
              type="button"
              aria-label="Más"
              aria-haspopup="dialog"
              aria-expanded={moreOpen}
              aria-current={moreActive ? "page" : undefined}
              onClick={() => setMoreOpen(true)}
              className={item}
            >
              <Entry icon="⋯" label="Más" />
            </button>
          )}
        </div>
      </nav>
      {!fits && (
        <Sheet
          open={moreOpen}
          onClose={() => setMoreOpen(false)}
          title="Más apps"
        >
          <div className="grid grid-cols-3 gap-2">
            {hidden.map((m) => (
              <Link
                key={m.id}
                to="/h/$householdId/$moduleId"
                params={{ householdId, moduleId: m.id }}
                aria-label={m.name}
                onClick={() => setMoreOpen(false)}
                className={sheetItem}
              >
                <Entry icon={m.icon} label={m.name} />
              </Link>
            ))}
            <Link
              to="/h/$householdId/casa"
              params={params}
              aria-label="La casa"
              onClick={() => setMoreOpen(false)}
              className={sheetItem}
            >
              <Entry icon="⚙️" label="La casa" />
            </Link>
          </div>
        </Sheet>
      )}
    </>
  );
}
