import { Newspaper } from "lucide-react";
import { useState } from "react";
import { Alert, Badge, Card, Loading, Select } from "../components/ui";
import { useApi } from "../hooks";
import { useI18n } from "../i18n";
import { useDescribe } from "./describe";

export type Fact = {
  kind: string;
  company?: string;
  other?: string;
  item?: string;
  event?: string;
  amount?: number;
  days?: number;
  percent?: number;
  price?: number;
  value?: number;
  level?: number;
  text?: string;
};

type Edition = {
  day: number;
  facts: Fact[];
  headline?: string;
  articles?: { title: string; body: string }[];
  commentary?: string;
  letter?: string;
  wire: boolean;
};

type CourierResponse = { edition: Edition | null; days: number[] };

/** Writes the articles of a wire edition from its facts. */
export function useWireArticles() {
  const { label, credits, number } = useI18n();
  const d = useDescribe();
  return (facts: Fact[]) =>
    facts.map((f) => {
      const item = f.item ? d.item(f.item) : "";
      const vars = {
        company: f.company ?? "",
        other: f.other ?? "",
        item,
        amount: number(f.amount ?? 0),
        days: number(f.days ?? 0),
        percent: `${(f.percent ?? 0) > 0 ? "+" : "−"}${number(Math.abs(f.percent ?? 0))}`,
        price: credits(f.price ?? 0),
        value: credits(f.value ?? 0),
        level: number(f.level ?? 0),
        building: f.event ? d.building(f.event) : "",
        text: f.text ?? "",
        event: f.event ? label(`worldEvents.${f.event}.headline`, f.event, { item }) : "",
        claim:
          f.kind === "rumor" && f.event
            ? label(`rumors.claims.${f.event}`, "", { subject: f.company ?? "", item })
            : "",
      };
      return {
        title: label(`courier.facts.${f.kind}.title`, f.kind, vars),
        body: label(`courier.facts.${f.kind}.body`, "", vars),
      };
    });
}

export function Courier({ roundId }: { roundId: number }) {
  const { t, number } = useI18n();
  const [day, setDay] = useState(0);
  const { data, error, loading } = useApi<CourierResponse>(
    `/api/rounds/${roundId}/courier${day ? `?day=${day}` : ""}`,
    day ? undefined : 120,
  );
  const wire = useWireArticles();
  if (loading && !data) return <Loading />;
  if (error) return <Alert>{t("courier.error")}</Alert>;
  const e = data?.edition;
  if (!e) {
    return (
      <Card title={t("courier.title")} icon={<Newspaper className="size-4" />}>
        <p className="text-sm text-muted">{t("courier.none")}</p>
      </Card>
    );
  }
  const written = e.wire ? wire(e.facts) : (e.articles ?? []);
  // A wire edition leads with its first fact.
  const lead = e.wire ? written[0] : undefined;
  const articles = e.wire ? written.slice(1) : written;
  const headline = e.wire ? (lead?.title ?? t("courier.quiet")) : e.headline;
  return (
    <article className="space-y-4">
      <header className="space-y-2 border-b-2 border-double border-rule pb-3 text-center">
        <p className="font-mono text-xs uppercase tracking-[0.3em] text-muted">
          {t("courier.title")}
        </p>
        <h2 className="text-2xl font-bold leading-tight md:text-3xl">{headline}</h2>
        <div className="flex flex-wrap items-center justify-center gap-2 text-xs text-muted">
          <span>{t("courier.edition", { day: number(e.day + 1) })}</span>
          {e.wire && <Badge>{t("dashboard.newsWire")}</Badge>}
          {(data?.days.length ?? 0) > 1 && (
            <Select
              value={day || e.day}
              onChange={(ev) => setDay(Number(ev.target.value))}
              aria-label={t("courier.archive")}
              className="w-auto py-1 text-xs"
            >
              {[...(data?.days ?? [])].reverse().map((d) => (
                <option key={d} value={d}>
                  {t("courier.edition", { day: number(d + 1) })}
                </option>
              ))}
            </Select>
          )}
        </div>
      </header>
      {lead?.body && <p>{lead.body}</p>}
      {written.length === 0 && <p className="text-sm text-muted">{t("courier.quiet")}</p>}
      <div className="grid gap-4 md:grid-cols-2">
        {articles.map((a) => (
          <section key={`${a.title}|${a.body}`} className="space-y-1">
            <h3 className="font-semibold">{a.title}</h3>
            {a.body && <p className="text-sm text-muted">{a.body}</p>}
          </section>
        ))}
      </div>
      {(e.commentary || e.letter) && (
        <div className="grid gap-4 border-t border-rule pt-3 md:grid-cols-2">
          {e.commentary && (
            <section className="space-y-1">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-muted">
                {t("courier.commentary")}
              </h3>
              <p className="text-sm">{e.commentary}</p>
            </section>
          )}
          {e.letter && (
            <section className="space-y-1">
              <h3 className="text-xs font-semibold uppercase tracking-wider text-muted">
                {t("courier.letter")}
              </h3>
              <p className="text-sm italic">{e.letter}</p>
            </section>
          )}
        </div>
      )}
    </article>
  );
}
