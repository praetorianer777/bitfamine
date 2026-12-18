import { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router";
import { api } from "../api";
import { Alert, Badge, Button, Card, cx, Input, Loading } from "../components/ui";
import { Buildings } from "../game/Buildings";
import { formatDuration, useDescribe } from "../game/describe";
import { Market } from "../game/Market";
import type { Params, RoundView } from "../game/types";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";
import { statusTone } from "./Home";

type Act = (kind: string, params: Params) => Promise<boolean>;

function useClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);
  return now;
}

function Countdown({ view, fetchedAt }: { view: RoundView; fetchedAt: number }) {
  const { t } = useI18n();
  const now = useClock();
  if (view.next_tick_at === null) return null;
  const serverNow = view.now + (now - fetchedAt) / 1000;
  const seconds = Math.max(0, Math.round(view.next_tick_at - serverNow));
  return (
    <span className="font-mono">
      {seconds > 0
        ? t("dashboard.nextTick", { time: formatDuration(seconds) })
        : t("dashboard.tickDue")}
    </span>
  );
}

function Meter({
  label,
  value,
  max,
  text,
}: {
  label: string;
  value: number;
  max: number;
  text: string;
}) {
  const ratio = max > 0 ? Math.min(1, value / max) : value > 0 ? 1 : 0;
  return (
    <div className="rounded-lg border border-rule bg-paper/60 p-3">
      <p className="text-xs uppercase tracking-wide text-muted">{label}</p>
      <p className="mt-1 font-mono text-lg font-semibold tabular-nums">{text}</p>
      <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-rule/70">
        <div
          className={cx(
            "h-full rounded-full transition-all",
            value > max ? "bg-bad" : ratio > 0.85 ? "bg-warn" : "bg-good",
          )}
          style={{ width: `${ratio * 100}%` }}
        />
      </div>
    </div>
  );
}

function Header({ view, fetchedAt }: { view: RoundView; fetchedAt: number }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe();
  const { company, load, round } = view;
  return (
    <Card>
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-3xl font-bold">{company.name}</h1>
          <p className="mt-1 text-sm text-muted">
            {d.archetype(company.archetype)} · {round.name} ·{" "}
            {t("dashboard.dayTick", {
              day: view.day,
              tick: round.current_tick,
              total: round.total_ticks,
            })}
          </p>
        </div>
        <div className="flex flex-col items-end gap-1 text-sm text-muted">
          <Badge tone={statusTone[round.status]}>{label(`game.status.${round.status}`)}</Badge>
          <Countdown view={view} fetchedAt={fetchedAt} />
          {round.status === "finished" && (
            <Link
              to={`/round/${round.id}/results`}
              className="font-semibold text-accent hover:underline"
            >
              {t("results.finished")} {t("results.show")} →
            </Link>
          )}
        </div>
      </div>
      <div className="mt-5 grid grid-cols-2 gap-3 md:grid-cols-5">
        <div className="col-span-2 rounded-lg border border-rule bg-paper/60 p-3 md:col-span-1">
          <p className="text-xs uppercase tracking-wide text-muted">{t("dashboard.capital")}</p>
          <p
            className={cx(
              "mt-1 font-mono text-lg font-semibold tabular-nums",
              company.capital < 0 && "text-bad",
            )}
          >
            {credits(company.capital)}
          </p>
          <p className="mt-2 text-xs text-muted">
            {t("dashboard.reputation")}: {company.reputation}
          </p>
        </div>
        <Meter
          label={t("dashboard.engineers")}
          value={load.engineers_needed}
          max={company.engineers}
          text={t("dashboard.engineersBusy", {
            busy: load.engineers_needed,
            total: company.engineers,
          })}
        />
        <Meter
          label={t("dashboard.power")}
          value={load.power_needed}
          max={load.power}
          text={`${number(load.power_needed)} / ${number(load.power)} kW`}
        />
        <Meter
          label={t("dashboard.warehouse")}
          value={load.stored}
          max={load.storage}
          text={`${number(load.stored)} / ${number(load.storage)}`}
        />
        <Meter
          label={t("dashboard.officeSpace", { count: load.office })}
          value={company.engineers}
          max={load.office}
          text={`${company.engineers} / ${load.office}`}
        />
      </div>
    </Card>
  );
}

function Staff({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits } = useI18n();
  const [count, setCount] = useState("1");
  const n = Number.parseInt(count, 10);
  const valid = n >= 1 && n <= 100;
  return (
    <Card title={t("dashboard.staffTitle")}>
      <div className="flex flex-wrap items-end gap-2">
        <div className="w-24">
          <Input
            type="number"
            min={1}
            max={100}
            value={count}
            onChange={(e) => setCount(e.target.value)}
            aria-label={t("dashboard.count")}
          />
        </div>
        <Button disabled={!valid} onClick={() => act("hire", { count: n })}>
          {t("dashboard.hire")}
        </Button>
        <Button variant="secondary" disabled={!valid} onClick={() => act("fire", { count: n })}>
          {t("dashboard.fire")}
        </Button>
      </div>
      <p className="mt-3 text-xs text-muted">
        {t("dashboard.staffHint", {
          cost: credits(view.rules.hire_cost),
          salary: credits(view.rules.salary_per_day),
        })}
      </p>
    </Card>
  );
}

function Queue({ view, withdraw }: { view: RoundView; withdraw: (id: number) => void }) {
  const { t } = useI18n();
  const d = useDescribe();
  return (
    <Card title={t("dashboard.queueTitle")}>
      {view.queued.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.queueEmpty")}</p>
      ) : (
        <ul className="divide-y divide-rule/70 text-sm">
          {view.queued.map((q) => (
            <li key={q.id} className="flex items-center justify-between gap-2 py-2">
              <span>{d.action(q.kind, q.params)}</span>
              <Button variant="ghost" onClick={() => withdraw(q.id)}>
                {t("dashboard.withdraw")}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Log({ view }: { view: RoundView }) {
  const { t } = useI18n();
  const d = useDescribe();
  const names = useMemo(() => new Map(view.companies.map((c) => [c.id, c.name])), [view.companies]);
  const tpd = view.round.ticks_per_day;
  const when = (tick: number) => {
    const minutes = (tick % tpd) * view.round.tick_minutes;
    const time = `${String(Math.floor(minutes / 60)).padStart(2, "0")}:${String(minutes % 60).padStart(2, "0")}`;
    return t("dashboard.logTime", { day: Math.floor(tick / tpd) + 1, time });
  };
  return (
    <Card title={t("dashboard.logTitle")}>
      {view.events.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.logEmpty")}</p>
      ) : (
        <ol className="max-h-[32rem] space-y-2 overflow-y-auto pr-1 text-sm">
          {view.events.map((e) => (
            <li key={e.id} className="border-l-2 border-rule pl-3">
              <p className="text-xs text-muted">{when(e.tick)}</p>
              <p
                className={cx(
                  e.kind === "action_rejected" || e.kind === "overdrawn" ? "text-bad" : "",
                )}
              >
                {d.event(e, names)}
              </p>
            </li>
          ))}
        </ol>
      )}
    </Card>
  );
}

function Rivals({ view }: { view: RoundView }) {
  const { t } = useI18n();
  const d = useDescribe();
  const rivals = view.companies.filter((c) => c.id !== view.company.id);
  return (
    <Card title={t("dashboard.rivalsTitle")}>
      {rivals.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.rivalsEmpty")}</p>
      ) : (
        <ul className="space-y-1 text-sm">
          {rivals.map((c) => (
            <li key={c.id} className="flex justify-between gap-2">
              <span className="font-medium">
                {c.name} {c.bot && <Badge>{t("dashboard.bot")}</Badge>}
              </span>
              <span className="text-muted">{d.archetype(c.archetype)}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

export function Round() {
  const { id = "" } = useParams();
  const { t, error: describeError } = useI18n();
  const d = useDescribe();
  const path = `/api/rounds/${encodeURIComponent(id)}`;
  const view = useApi<RoundView>(path, 15);
  const [fetchedAt, setFetchedAt] = useState(() => Date.now());
  const [notice, setNotice] = useState<string | null>(null);
  const action = useAction();

  useEffect(() => {
    if (view.data) setFetchedAt(Date.now());
  }, [view.data]);

  const act = useCallback<Act>(
    async (kind, params) => {
      setNotice(null);
      const result = await action.run(() => api.post(`${path}/actions`, { kind, params }));
      if (!result) return false;
      setNotice(t("dashboard.queued", { action: d.action(kind, params) }));
      await view.reload();
      return true;
    },
    [action.run, path, t, d, view.reload],
  );

  const withdraw = useCallback(
    async (actionId: number) => {
      setNotice(null);
      await action.run(() => api.delete(`${path}/actions/${actionId}`));
      await view.reload();
    },
    [action.run, path, view.reload],
  );

  if (view.loading && !view.data) return <Loading />;
  if (!view.data) {
    return (
      <Card>
        <Alert>{describeError(view.error ?? "internal")}</Alert>
        <Link to="/" className="mt-4 inline-block text-accent hover:underline">
          {t("notFound.back")}
        </Link>
      </Card>
    );
  }

  const data = view.data;
  return (
    <>
      <Header view={data} fetchedAt={fetchedAt} />
      {(notice || action.error) && (
        <div className="sticky top-2 z-10">
          {action.error ? (
            <Alert>{describeError(action.error)}</Alert>
          ) : (
            <Alert tone="good">{notice}</Alert>
          )}
        </div>
      )}
      <div className="grid gap-6 lg:grid-cols-3">
        <div className="space-y-6 lg:col-span-2">
          <Buildings view={data} act={act} />
          <Market view={data} act={act} />
          <Staff view={data} act={act} />
        </div>
        <div className="space-y-6">
          <Queue view={data} withdraw={withdraw} />
          <Log view={data} />
          <Rivals view={data} />
        </div>
      </div>
    </>
  );
}
