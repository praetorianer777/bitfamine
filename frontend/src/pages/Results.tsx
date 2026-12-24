import { Link, useParams } from "react-router";
import { Alert, Badge, Card, cx, Loading } from "../components/ui";
import { type Fact, useWireArticles } from "../game/Courier";
import { useDescribe } from "../game/describe";
import type { RoundSummary } from "../game/types";
import { useApi } from "../hooks";
import { useI18n } from "../i18n";

type Standing = {
  rank: number;
  company_id: number;
  name: string;
  archetype: string;
  bot: boolean;
  llm: boolean;
  score: number;
  value: number;
  capital: number;
  goods: number;
  buildings: number;
  debt: number;
  contracts: number;
  shares: number;
  market_share_bps: number;
  reputation: number;
  value_points: number;
  market_points: number;
  reputation_points: number;
  project_points: number;
  tender_points: number;
  titles: string[];
};

type Award = { title: string; company_ids: number[]; figure: number };

type Negotiation = {
  thread: number;
  outcome: "accepted" | "rejected" | "withdrawn" | "expired" | "open";
  offers: {
    id: number;
    tick: number;
    from: number;
    to: number;
    terms: { item: string; units_per_day: number; days: number; price: number };
    message?: string;
  }[];
};

type Chronicle = {
  round: string;
  days: number;
  standings: { rank: number; name: string; value: number; score: number; titles: string[] }[];
  story: { day: number; headline?: string; fact: Fact }[];
  title?: string;
  paragraphs?: string[];
  wire: boolean;
};

type ResultsResponse = {
  chronicle: Chronicle | null;
  negotiations: Negotiation[];
  names: Record<string, string>;
  round: RoundSummary;
  final: boolean;
  results: { standings: Standing[]; awards: Award[] };
  points: { value: number; market: number; reputation: number; project: number; tender: number };
};

const moneyTitles = new Set(["exchange_patron", "big_spender", "biggest_employer"]);

function ScoreBar({ s, max }: { s: Standing; max: number }) {
  const { t } = useI18n();
  const parts = [
    { points: s.value_points, className: "bg-accent", label: t("results.partValue") },
    { points: s.market_points, className: "bg-good", label: t("results.partMarket") },
    { points: s.project_points, className: "bg-good", label: t("results.partProject") },
    { points: s.tender_points, className: "bg-hot", label: t("results.partTender") },
    { points: s.reputation_points, className: "bg-warn", label: t("results.partReputation") },
  ];
  return (
    <div className="flex h-2 w-full overflow-hidden rounded-full bg-rule/50">
      {parts.map((p) => (
        <div
          key={p.label}
          className={p.className}
          style={{ width: `${(100 * p.points) / max}%` }}
          title={`${p.label}: ${p.points}`}
        />
      ))}
    </div>
  );
}

function ChronicleCard({ chronicle: c }: { chronicle: Chronicle }) {
  const { t, credits, number } = useI18n();
  const wire = useWireArticles();
  const facts = wire(c.story.map((d) => d.fact));
  const [winner, second] = c.standings;
  return (
    <Card title={c.wire ? t("results.chronicle") : (c.title ?? t("results.chronicle"))}>
      {c.wire && <Badge>{t("dashboard.newsWire")}</Badge>}
      <div className="mt-2 space-y-3 text-sm leading-relaxed">
        {c.wire ? (
          <>
            {winner && (
              <p>
                {t("results.chronicleWinner", {
                  round: c.round,
                  days: number(c.days),
                  winner: winner.name,
                  value: credits(winner.value),
                })}
                {second &&
                  ` ${t("results.chronicleSecond", { second: second.name, value: credits(second.value) })}`}
              </p>
            )}
            <ol className="space-y-2">
              {c.story.map((d, i) => (
                <li key={d.day} className="flex gap-3">
                  <span className="shrink-0 font-mono text-xs leading-5 text-muted">
                    {t("results.chronicleDay", { day: number(d.day) })}
                  </span>
                  <span>
                    <span className="font-semibold">{d.headline || facts[i]?.title}</span>
                    {facts[i]?.body && <span className="text-muted"> {facts[i].body}</span>}
                  </span>
                </li>
              ))}
            </ol>
          </>
        ) : (
          (c.paragraphs ?? []).map((p) => <p key={p}>{p}</p>)
        )}
      </div>
    </Card>
  );
}

function Negotiations({
  negotiations,
  names,
  ticksPerDay,
}: {
  negotiations: Negotiation[];
  names: Record<string, string>;
  ticksPerDay: number;
}) {
  const { t, credits, number } = useI18n();
  const d = useDescribe();
  const name = (id: number) => names[String(id)] ?? `#${id}`;
  return (
    <Card title={t("results.negotiations")}>
      <p className="mb-3 text-sm text-muted">{t("results.negotiationsHint")}</p>
      {negotiations.length === 0 ? (
        <p className="text-sm text-muted">{t("results.noNegotiations")}</p>
      ) : (
        <ul className="space-y-2">
          {negotiations.map((n) => {
            const first = n.offers[0];
            if (!first) return null;
            return (
              <li key={n.thread} className="rounded-lg border border-rule bg-paper/60">
                <details>
                  <summary className="cursor-pointer p-3 text-sm">
                    <span className="font-semibold">
                      {name(first.from)} ↔ {name(first.to)}
                    </span>{" "}
                    · {d.item(first.terms.item)} · {t(`results.outcomes.${n.outcome}`)}
                  </summary>
                  <ol className="space-y-2 border-t border-rule p-3 text-sm">
                    {n.offers.map((o) => (
                      <li key={o.id}>
                        <p className="font-mono text-xs text-muted">
                          {t("results.offerLine", {
                            day: number(Math.floor(o.tick / ticksPerDay) + 1),
                            from: name(o.from),
                            units: number(o.terms.units_per_day),
                            days: number(o.terms.days),
                            price: credits(o.terms.price),
                          })}
                        </p>
                        {o.message && <p className="mt-1 italic">„{o.message}“</p>}
                      </li>
                    ))}
                  </ol>
                </details>
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}

export function Results() {
  const { id = "" } = useParams();
  const { t, label, credits, number, error: describeError } = useI18n();
  const d = useDescribe();
  const results = useApi<ResultsResponse>(`/api/rounds/${encodeURIComponent(id)}/results`);

  if (results.loading) return <Loading />;
  if (results.error || !results.data) {
    return <Alert>{describeError(results.error ?? "internal")}</Alert>;
  }
  const { round, final, points } = results.data;
  const { standings, awards } = results.data.results;
  const maxScore =
    points.value + points.market + points.reputation + points.project + points.tender;
  const names = new Map(standings.map((s) => [s.company_id, s.name]));
  const titleName = (key: string) => label(`results.titles.${key}.name`, key);

  return (
    <>
      <div>
        <h1 className="text-2xl font-bold sm:text-3xl">
          {final
            ? t("results.title", { round: round.name })
            : t("results.preview", { round: round.name })}
        </h1>
        <p className="mt-1 text-sm text-muted">{t("results.scoring", points)}</p>
      </div>
      {!final && <Alert tone="good">{t("results.previewHint")}</Alert>}

      <Card title={t("results.ranking")}>
        <ol className="divide-y divide-rule/70">
          {standings.map((s) => (
            <li
              key={s.company_id}
              className={cx(
                "grid gap-2 py-3 first:pt-0 last:pb-0 sm:grid-cols-[3rem_1fr_14rem]",
                s.company_id === round.company_id && "rounded-lg bg-accent/5",
              )}
            >
              <span
                className={cx(
                  "font-display text-3xl font-bold tabular-nums",
                  s.rank === 1 ? "text-accent" : "text-muted",
                )}
              >
                {s.rank}.
              </span>
              <div className="min-w-0 space-y-1">
                <p className="font-semibold">
                  {s.name} {s.bot && <Badge>{t("dashboard.bot")}</Badge>}
                  {s.llm && <Badge tone="accent">{t("dashboard.llm")}</Badge>}{" "}
                  {s.company_id === round.company_id && (
                    <Badge tone="accent">{t("results.you")}</Badge>
                  )}
                </p>
                <p className="text-sm text-muted">
                  {d.archetype(s.archetype)} · {t("results.value")} {credits(s.value)} ·{" "}
                  {t("results.marketShare", { share: number(s.market_share_bps / 100) })} ·{" "}
                  {t("dashboard.reputation")} {s.reputation}
                </p>
                <p className="text-xs text-muted">
                  {t("results.valueParts", {
                    capital: credits(s.capital),
                    goods: credits(s.goods),
                    buildings: credits(s.buildings),
                  })}
                  {s.debt > 0 && ` − ${t("results.debtPart", { debt: credits(s.debt) })}`}
                  {s.shares !== 0 &&
                    ` ${s.shares > 0 ? "+" : "−"} ${t("results.sharesPart", { value: credits(Math.abs(s.shares)) })}`}
                  {s.contracts !== 0 &&
                    ` ${s.contracts > 0 ? "+" : "−"} ${t("results.contractsPart", { value: credits(Math.abs(s.contracts)) })}`}
                </p>
                {s.titles.length > 0 && (
                  <div className="flex flex-wrap gap-1">
                    {s.titles.map((title) => (
                      <Badge key={title} tone="warn">
                        {titleName(title)}
                      </Badge>
                    ))}
                  </div>
                )}
              </div>
              <div className="space-y-1 sm:text-right">
                <p className="font-mono text-2xl font-semibold tabular-nums">
                  {t("results.points", { points: number(s.score) })}
                </p>
                <ScoreBar s={s} max={maxScore} />
                <p className="text-xs text-muted">
                  {s.value_points} + {s.market_points} + {s.project_points} + {s.tender_points} +{" "}
                  {s.reputation_points}
                </p>
              </div>
            </li>
          ))}
        </ol>
      </Card>

      <Card title={t("results.awards")}>
        {awards.length === 0 ? (
          <p className="text-sm text-muted">{t("results.noAwards")}</p>
        ) : (
          <ul className="grid gap-3 sm:grid-cols-2">
            {awards.map((a) => (
              <li key={a.title} className="rounded-lg border border-rule bg-paper/60 p-3">
                <p className="font-display text-lg font-semibold">{titleName(a.title)}</p>
                <p className="text-sm">{a.company_ids.map((id) => names.get(id)).join(", ")}</p>
                <p className="mt-1 text-xs text-muted">
                  {label(`results.titles.${a.title}.why`)}:{" "}
                  {moneyTitles.has(a.title) ? credits(a.figure) : number(a.figure)}
                </p>
              </li>
            ))}
          </ul>
        )}
      </Card>

      {results.data.chronicle && <ChronicleCard chronicle={results.data.chronicle} />}

      <Negotiations
        negotiations={results.data.negotiations}
        names={results.data.names}
        ticksPerDay={round.ticks_per_day}
      />

      <p className="text-sm">
        <Link
          to={round.company_id ? `/round/${round.id}` : "/"}
          className="text-accent hover:underline"
        >
          {round.company_id ? t("results.backToCompany") : t("results.backHome")}
        </Link>
      </p>
    </>
  );
}
