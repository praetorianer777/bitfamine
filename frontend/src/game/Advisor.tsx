import { ConciergeBell } from "lucide-react";
import { Badge, Card } from "../components/ui";
import { useI18n } from "../i18n";
import { useDescribe } from "./describe";
import type { RoundView } from "./types";

export function Advisor({ view }: { view: RoundView }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const n = view.advisor;
  if (!n) return null;
  const s = n.summary;
  return (
    <Card title={t("advisor.title")} icon={<ConciergeBell className="size-4" />}>
      {n.wire && <Badge>{t("advisor.wire")}</Badge>}
      {n.text ? (
        <p className="mt-1 text-sm italic">{n.text}</p>
      ) : (
        <div className="mt-2 space-y-2 text-sm">
          <p>
            {t("advisor.summary", {
              day: number(n.day),
              before: credits(s.capital_before),
              capital: credits(s.capital),
              revenue: credits(s.revenue),
              costs: credits(s.costs),
            })}
          </p>
          <ul className="list-disc space-y-1 pl-5">
            {n.hints.length === 0 && <li>{t("advisor.hints.fine")}</li>}
            {n.hints.map((h) => (
              <li key={`${h.kind}-${h.building ?? ""}-${h.reason ?? ""}-${h.item ?? ""}`}>
                {label(`advisor.hints.${h.kind}`, h.kind, {
                  value: credits(h.value ?? 0),
                  count: number(h.count ?? 0),
                  building: h.building ? d.building(h.building) : "",
                  reason: h.reason ? d.idle(h.reason) : "",
                  item: h.item ? d.item(h.item) : "",
                  other: h.other ?? "",
                  days: number(h.days ?? 0),
                })}
              </li>
            ))}
          </ul>
        </div>
      )}
    </Card>
  );
}
