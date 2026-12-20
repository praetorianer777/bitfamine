import { Gavel } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, Select } from "../components/ui";
import { useI18n } from "../i18n";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

function Statement({ id, act, max }: { id: number; act: Act; max: number }) {
  const { t } = useI18n();
  const [text, setText] = useState("");
  return (
    <form
      className="mt-2 flex flex-col gap-2"
      onSubmit={async (e) => {
        e.preventDefault();
        if (await act("suit_statement", { lawsuit_id: id, text })) setText("");
      }}
    >
      <textarea
        value={text}
        onChange={(e) => setText(e.target.value)}
        maxLength={max}
        rows={2}
        placeholder={t("court.statementPlaceholder")}
        aria-label={t("court.statement")}
        className="w-full rounded-md border border-rule bg-panel px-3 py-2 text-sm"
      />
      <Button size="sm" variant="ghost" type="submit" disabled={text.trim() === ""}>
        {t("court.submitStatement")}
      </Button>
    </form>
  );
}

export function Court({ view, act }: { view: RoundView; act: Act }) {
  const { t, label, credits, number } = useI18n();
  const rivals = view.companies.filter((c) => c.id !== view.company.id && !c.npc);
  const [target, setTarget] = useState(rivals[0]?.id ?? 0);
  const [kind, setKind] = useState(view.rules.suit_kinds[0] ?? "patent");
  const evidence = view.evidence[target]?.[kind] ?? 0;
  return (
    <Card
      title={t("court.title")}
      icon={<Gavel className="size-4" />}
      collapsible={view.lawsuits.length === 0}
    >
      {view.lawsuits.length === 0 ? (
        <p className="text-sm text-muted">{t("court.none")}</p>
      ) : (
        <ul className="divide-y divide-rule text-sm">
          {view.lawsuits.map((l) => (
            <li key={l.id} className="py-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span>
                  {t("court.case", {
                    plaintiff: l.plaintiff,
                    defendant: l.defendant,
                    kind: label(`court.kinds.${l.kind}`, l.kind),
                  })}
                </span>
                {l.verdict ? (
                  <Badge tone={(l.plaintive ? l.damages > 0 : l.damages <= 0) ? "good" : "bad"}>
                    {label(`court.verdicts.${l.verdict}`, l.verdict)}
                  </Badge>
                ) : (
                  <Badge>
                    {t("court.hearing", {
                      day: number(Math.floor(l.hearing_tick / view.round.ticks_per_day) + 1),
                    })}
                  </Badge>
                )}
              </div>
              <p className="text-xs text-muted">
                {t("court.evidence", { n: number(l.evidence) })}
                {l.verdict &&
                  l.damages !== 0 &&
                  ` · ${t("court.damages", { amount: credits(Math.abs(l.damages)) })}`}
              </p>
              {!l.verdict && !l.stated && (
                <Statement id={l.id} act={act} max={view.rules.max_release} />
              )}
            </li>
          ))}
        </ul>
      )}
      {rivals.length > 0 && (
        <div className="mt-3 space-y-2 border-t border-rule pt-3">
          <div className="flex flex-wrap items-center gap-2">
            <Select
              value={target}
              onChange={(e) => setTarget(Number(e.target.value))}
              aria-label={t("court.defendant")}
              className="w-auto py-1 text-sm"
            >
              {rivals.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </Select>
            <Select
              value={kind}
              onChange={(e) => setKind(e.target.value)}
              aria-label={t("court.kind")}
              className="w-auto py-1 text-sm"
            >
              {view.rules.suit_kinds.map((k) => (
                <option key={k} value={k}>
                  {label(`court.kinds.${k}`, k)}
                </option>
              ))}
            </Select>
            <Button
              size="sm"
              variant="secondary"
              disabled={view.company.capital < view.rules.filing_cost}
              onClick={() => act("sue", { defendant_id: target, kind })}
            >
              {t("court.sue", { cost: credits(view.rules.filing_cost) })}
            </Button>
          </div>
          <p className="text-xs text-muted">{t("court.hint", { n: number(evidence) })}</p>
        </div>
      )}
    </Card>
  );
}
