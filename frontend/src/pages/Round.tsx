import {
  Clock,
  Eye,
  Factory,
  Handshake,
  Hourglass,
  Landmark,
  LayoutDashboard,
  type LucideIcon,
  Megaphone,
  Newspaper,
  Receipt,
  ScrollText,
  Swords,
  Trophy,
  Users,
} from "lucide-react";
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { api } from "../api";
import { Alert, Badge, Bar, Button, Card, cx, Input, Loading, Select } from "../components/ui";
import { Advisor } from "../game/Advisor";
import { Buildings, Constructions } from "../game/Buildings";
import { Campaigns } from "../game/Campaigns";
import { Consortium } from "../game/Consortium";
import { Contracts } from "../game/Contracts";
import { Courier } from "../game/Courier";
import { Court } from "../game/Court";
import { useClock } from "../game/clock";
import { formatDuration, useDescribe } from "../game/describe";
import { FirstSteps } from "../game/FirstSteps";
import { Focus } from "../game/Focus";
import { Gray } from "../game/Gray";
import { Interview, useInterviewQuestions } from "../game/Interview";
import { Market } from "../game/Market";
import { Megaproject } from "../game/Megaproject";
import { Flow, Hints, Since } from "../game/Overview";
import { Research } from "../game/Research";
import { Rumors } from "../game/Rumors";
import { Shares } from "../game/Shares";
import { Standing } from "../game/Standing";
import { Tenders } from "../game/Tenders";
import type { GameEvent, Params, RoundView } from "../game/types";
import { useWhen } from "../game/when";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";
import { statusTone } from "./Home";

type Act = (kind: string, params: Params) => Promise<boolean>;

const tabs = ["overview", "plant", "market", "contracts", "courier", "company"] as const;
type Tab = (typeof tabs)[number];
const tabIcons: Record<Tab, LucideIcon> = {
  overview: LayoutDashboard,
  plant: Factory,
  market: Landmark,
  contracts: Handshake,
  courier: Newspaper,
  company: Users,
};

function Countdown({ view, fetchedAt }: { view: RoundView; fetchedAt: number }) {
  const { t } = useI18n();
  const now = useClock();
  if (view.next_tick_at === null) return null;
  const serverNow = view.now + (now - fetchedAt) / 1000;
  const seconds = Math.max(0, Math.round(view.next_tick_at - serverNow));
  return (
    <span
      className="flex items-center gap-1.5 font-mono text-xs text-accent"
      title={t("dashboard.nextTickTitle")}
    >
      <Clock className="size-3.5" />
      {seconds > 0 ? formatDuration(seconds) : t("dashboard.tickDue")}
    </span>
  );
}

function Gauge({
  label,
  text,
  value,
  max,
}: {
  label: string;
  text: string;
  value: number;
  max: number;
}) {
  return (
    <div className="min-w-0 space-y-1">
      <div className="flex items-baseline justify-between gap-2">
        <span className="text-[0.68rem] uppercase tracking-widest text-muted">{label}</span>
        <span className="truncate font-mono text-xs">{text}</span>
      </div>
      <Bar value={value} max={max} />
    </div>
  );
}

function StatusBar({ view, fetchedAt }: { view: RoundView; fetchedAt: number }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe();
  const { company, load, round } = view;
  const days = Math.round(round.total_ticks / round.ticks_per_day);
  return (
    <div className="sticky top-[57px] z-20 -mx-4 -mt-6 border-b border-rule bg-paper/85 px-4 py-3 backdrop-blur-md">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
        <div className="min-w-0">
          <h1 className="text-lg font-extrabold uppercase text-glow sm:text-xl">{company.name}</h1>
          <div className="flex flex-wrap items-center gap-x-2 text-xs text-muted">
            <span>{d.archetype(company.archetype)}</span>
            <span>·</span>
            <span>{round.name}</span>
            <span>·</span>
            <span className="font-mono">{t("dashboard.dayOf", { day: view.day, days })}</span>
            <Countdown view={view} fetchedAt={fetchedAt} />
            {round.status !== "running" && (
              <Badge tone={statusTone[round.status]}>{label(`game.status.${round.status}`)}</Badge>
            )}
          </div>
        </div>
        <div className="ml-auto text-right">
          <p className="text-[0.68rem] uppercase tracking-widest text-muted">
            {t("dashboard.capital")}
          </p>
          <p
            className={cx(
              "font-mono text-xl font-bold sm:text-2xl",
              company.capital < 0 ? "text-bad" : "text-accent text-glow",
            )}
          >
            {credits(company.capital)}
          </p>
        </div>
      </div>
      <div className="mt-2 grid grid-cols-2 gap-x-6 gap-y-2 md:grid-cols-4">
        <Gauge
          label={t("dashboard.engineers")}
          text={`${load.engineers_needed}/${company.engineers}`}
          value={load.engineers_needed}
          max={company.engineers}
        />
        <Gauge
          label={t("dashboard.power")}
          text={`${number(load.power_needed)}/${number(load.power)} kW`}
          value={load.power_needed}
          max={load.power}
        />
        <Gauge
          label={t("dashboard.warehouse")}
          text={`${number(load.stored)}/${number(load.storage)}`}
          value={load.stored}
          max={load.storage}
        />
        <Gauge
          label={t("dashboard.office")}
          text={`${company.engineers}/${load.office}`}
          value={company.engineers}
          max={load.office}
        />
      </div>
    </div>
  );
}

function TabBar({ tab, setTab }: { tab: Tab; setTab: (tab: Tab) => void }) {
  const { label } = useI18n();
  const button = (name: Tab, mobile: boolean) => {
    const Icon = tabIcons[name];
    return (
      <button
        key={name}
        type="button"
        role="tab"
        aria-selected={tab === name}
        onClick={() => setTab(name)}
        className={cx(
          "flex items-center justify-center font-semibold uppercase tracking-wider transition",
          mobile
            ? "flex-1 flex-col gap-0.5 py-2 text-[0.62rem]"
            : "gap-2 border-b-2 px-4 py-2.5 text-sm",
          tab === name
            ? cx("text-accent text-glow", !mobile && "border-accent")
            : cx("text-muted hover:text-ink", !mobile && "border-transparent"),
        )}
      >
        <Icon className={mobile ? "size-5" : "size-4"} />
        {label(`dashboard.tabs.${name}`)}
      </button>
    );
  };
  return (
    <>
      <div role="tablist" className="hidden border-b border-rule md:flex">
        {tabs.map((name) => button(name, false))}
      </div>
      <div
        role="tablist"
        className="fixed inset-x-0 bottom-0 z-30 flex border-t border-rule bg-paper/90 pb-[env(safe-area-inset-bottom)] backdrop-blur-md md:hidden"
      >
        {tabs.map((name) => button(name, true))}
      </div>
    </>
  );
}

function Espionage({ view, act }: { view: RoundView; act: Act }) {
  const { t, label, credits, number } = useI18n();
  const rivals = view.companies.filter((c) => c.id !== view.company.id && !c.npc);
  const [target, setTarget] = useState(rivals[0]?.id ?? 0);
  const [mission, setMission] = useState(view.rules.spy_missions[0] ?? "stock");
  const { company, rules } = view;
  return (
    <Card title={t("spy.title")} icon={<Eye className="size-4" />} collapsible>
      <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
        <span>{t("spy.security", { level: number(company.security) })}</span>
        {company.security_cost > 0 && (
          <Button
            size="sm"
            variant="ghost"
            disabled={company.capital < company.security_cost}
            onClick={() => act("raise_security", {})}
          >
            {t("spy.raise", { cost: credits(company.security_cost) })}
          </Button>
        )}
      </div>
      <p className="mt-1 text-xs text-muted">
        {t("spy.securityHint", { upkeep: credits(rules.security_upkeep) })}
      </p>
      {rivals.length > 0 && (
        <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-rule pt-3">
          <Select
            value={target}
            onChange={(e) => setTarget(Number(e.target.value))}
            aria-label={t("spy.target")}
            className="w-auto py-1 text-sm"
          >
            {rivals.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </Select>
          <Select
            value={mission}
            onChange={(e) => setMission(e.target.value)}
            aria-label={t("spy.mission")}
            className="w-auto py-1 text-sm"
          >
            {rules.spy_missions.map((m) => (
              <option key={m} value={m}>
                {label(`spy.missions.${m}`, m)}
              </option>
            ))}
          </Select>
          <Button
            size="sm"
            variant="secondary"
            disabled={company.capital < rules.spy_cost}
            onClick={() => act("spy", { target_id: target, mission })}
          >
            {t("spy.send", { cost: credits(rules.spy_cost) })}
          </Button>
        </div>
      )}
      <p className="mt-2 text-xs text-muted">{t("spy.hint")}</p>
    </Card>
  );
}

function Poach({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const rivals = view.companies.filter((c) => c.id !== view.company.id && !c.npc);
  const [target, setTarget] = useState(rivals[0]?.id ?? 0);
  const [count, setCount] = useState(1);
  if (rivals.length === 0) return null;
  const bonus = view.rules.poach_bonus * count;
  return (
    <div className="mt-4 space-y-2 border-t border-rule pt-3">
      <h3 className="text-sm font-semibold">{t("poach.title")}</h3>
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={target}
          onChange={(e) => setTarget(Number(e.target.value))}
          aria-label={t("poach.target")}
          className="w-auto py-1 text-sm"
        >
          {rivals.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </Select>
        <Select
          value={count}
          onChange={(e) => setCount(Number(e.target.value))}
          aria-label={t("dashboard.count")}
          className="w-auto py-1 text-sm"
        >
          {Array.from({ length: view.rules.max_poach }, (_, i) => i + 1).map((n) => (
            <option key={n} value={n}>
              {number(n)}
            </option>
          ))}
        </Select>
        <Button
          size="sm"
          variant="secondary"
          disabled={view.company.capital < bonus}
          onClick={() => act("poach", { target_id: target, count })}
        >
          {t("poach.do", { cost: credits(bonus) })}
        </Button>
      </div>
      <p className="text-xs text-muted">{t("poach.hint")}</p>
    </div>
  );
}

function Staff({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits } = useI18n();
  const [count, setCount] = useState("1");
  const n = Number.parseInt(count, 10);
  const valid = n >= 1 && n <= 100;
  return (
    <Card title={t("dashboard.staffTitle")} icon={<Users className="size-4" />}>
      <p className="mb-3 text-sm">
        {t("dashboard.staffNow", {
          engineers: view.company.engineers,
          busy: view.load.engineers_needed,
          office: view.load.office,
        })}
      </p>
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
      {view.load.hiring > 0 && (
        <p className="mt-2 flex flex-wrap items-center gap-2 text-xs text-warn">
          {t("dashboard.hiringWaits", { n: view.load.hiring })}
          <Button size="sm" variant="ghost" onClick={() => act("cancel_hiring", {})}>
            {t("dashboard.dropHiring")}
          </Button>
        </p>
      )}
      <p className="mt-3 text-xs text-muted">
        {t("dashboard.staffHint", {
          cost: credits(view.rules.hire_cost),
          salary: credits(view.rules.salary_per_day),
        })}
      </p>
      <p className="mt-1 text-xs text-muted">
        {t("poach.morale", { morale: view.company.morale })}
      </p>
      <Poach view={view} act={act} />
    </Card>
  );
}

function Costs({ view }: { view: RoundView }) {
  const { t, credits } = useI18n();
  const { costs } = view;
  const rows = [
    ["dashboard.costsSalaries", costs.salaries],
    ["dashboard.costsPower", costs.power],
    ["dashboard.costsMaintenance", costs.maintenance],
    ["dashboard.costsStorage", costs.storage],
    ["dashboard.costsInterest", costs.interest],
  ] as const;
  return (
    <Card title={t("dashboard.costsTitle")} icon={<Receipt className="size-4" />}>
      <dl className="space-y-1 text-sm">
        {rows.map(([key, value]) => (
          <div key={key} className="flex justify-between gap-2">
            <dt className="text-muted">{t(key)}</dt>
            <dd className="font-mono">{credits(value)}</dd>
          </div>
        ))}
        <div className="flex justify-between gap-2 border-t border-rule pt-1 font-semibold">
          <dt>{t("dashboard.costsTotal")}</dt>
          <dd className={cx("font-mono", costs.total > view.company.capital && "text-bad")}>
            {credits(costs.total)}
          </dd>
        </div>
      </dl>
      <p className="mt-3 text-xs text-muted">{t("dashboard.costsHint")}</p>
    </Card>
  );
}

/** Up to ten loan amounts in whole steps, spread up to the most the company may borrow. */
function loanAmounts(max: number, step: number): number[] {
  const steps = Math.floor(max / step);
  const count = Math.min(steps, 10);
  return Array.from({ length: count }, (_, i) => Math.ceil(((i + 1) * steps) / count) * step);
}

function Loans({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const { company, rules } = view;
  const step = rules.loan_step;
  const [amount, setAmount] = useState(step);
  const [days, setDays] = useState(rules.loan_days[0] ?? 5);
  const chosen = Math.min(amount, company.max_loan);
  return (
    <Card title={t("dashboard.loansTitle")} icon={<Landmark className="size-4" />}>
      {company.red_days > 0 && (
        <Alert>{t("dashboard.loansRed", { days: number(company.red_days) })}</Alert>
      )}
      {company.loans.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.loansNone")}</p>
      ) : (
        <ul className="divide-y divide-rule text-sm">
          {company.loans.map((l) => (
            <li key={l.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
              <span className="font-mono">
                {credits(l.principal)} ·{" "}
                {t("dashboard.loanDue", {
                  day: number(Math.floor(l.due_tick / view.round.ticks_per_day) + 1),
                })}
              </span>
              <Button
                size="sm"
                variant="ghost"
                disabled={company.capital < l.principal}
                onClick={() => act("repay_loan", { loan_id: l.id })}
              >
                {t("dashboard.loanRepay")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-xs text-muted">
        {t("dashboard.loansHint", {
          rate: number(company.interest_bps / 100),
          max: credits(company.max_loan),
        })}
      </p>
      {company.max_loan >= step && (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Select
            value={chosen}
            onChange={(e) => setAmount(Number(e.target.value))}
            aria-label={t("dashboard.loanAmount")}
            className="w-auto py-1 text-sm"
          >
            {loanAmounts(company.max_loan, step).map((v) => (
              <option key={v} value={v}>
                {credits(v)}
              </option>
            ))}
          </Select>
          <Select
            value={days}
            onChange={(e) => setDays(Number(e.target.value))}
            aria-label={t("dashboard.loanDays")}
            className="w-auto py-1 text-sm"
          >
            {rules.loan_days.map((d) => (
              <option key={d} value={d}>
                {t("dashboard.loanDaysOption", { days: number(d) })}
              </option>
            ))}
          </Select>
          <Button
            size="sm"
            variant="secondary"
            onClick={() => act("take_loan", { amount: chosen, days })}
          >
            {t("dashboard.loanTake")}
          </Button>
        </div>
      )}
    </Card>
  );
}

function Queue({ view, withdraw }: { view: RoundView; withdraw: (id: number) => void }) {
  const { t } = useI18n();
  const d = useDescribe(view.buildings);
  return (
    <Card title={t("dashboard.queueTitle")} icon={<Hourglass className="size-4" />}>
      {view.queued.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.queueEmpty")}</p>
      ) : (
        <ul className="divide-y divide-rule text-sm">
          {view.queued.map((q) => (
            <li key={q.id} className="flex items-center justify-between gap-2 py-2">
              <span>{d.action(q.kind, q.params)}</span>
              <Button size="sm" variant="ghost" onClick={() => withdraw(q.id)}>
                {t("dashboard.withdraw")}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

const badEvents = new Set(["action_rejected", "overdrawn", "building_idle"]);

function PressRelease({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits } = useI18n();
  const d = useDescribe(view.buildings);
  const [text, setText] = useState("");
  const [item, setItem] = useState(view.rules.contract_items[0] ?? "wafer");
  const done = view.company.release_day === view.day;
  const cost = view.rules.press_release_cost;
  return (
    <Card title={t("press.title")} icon={<Megaphone className="size-4" />}>
      <p className="text-xs text-muted">{t("press.hint", { cost: credits(cost) })}</p>
      {done ? (
        <p className="mt-3 text-sm">{t("press.done")}</p>
      ) : (
        <form
          className="mt-3 space-y-2"
          onSubmit={async (e) => {
            e.preventDefault();
            if (await act("press_release", { text, item })) setText("");
          }}
        >
          <textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            maxLength={view.rules.max_release}
            rows={3}
            placeholder={t("press.placeholder")}
            aria-label={t("press.text")}
            className="w-full rounded-md border border-rule bg-panel px-3 py-2 text-sm"
          />
          <div className="flex flex-wrap items-center gap-2">
            <Select
              value={item}
              onChange={(e) => setItem(e.target.value)}
              aria-label={t("press.item")}
              className="w-auto py-1 text-sm"
            >
              {view.rules.contract_items.map((i) => (
                <option key={i} value={i}>
                  {d.item(i)}
                </option>
              ))}
            </Select>
            <Button
              size="sm"
              variant="secondary"
              type="submit"
              disabled={text.trim() === "" || view.company.capital < cost}
            >
              {t("press.publish", { cost: credits(cost) })}
            </Button>
          </div>
        </form>
      )}
    </Card>
  );
}

function InterviewNews({ e, when }: { e: GameEvent; when: (tick: number) => string }) {
  const { t, label, number } = useI18n();
  const questionsFor = useInterviewQuestions();
  const p = e.payload;
  const name = String(p.name ?? "");
  const topic = label(`interview.topics.${p.topic}`, String(p.topic ?? ""));
  const rep = Number(p.reputation ?? 0);
  if (e.kind === "interview_declined") {
    return (
      <li className="space-y-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="font-semibold text-warn">
            {t("interview.declinedHeadline", { name, topic })}
          </span>
          <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
        </div>
        <p className="text-xs text-muted">{t("interview.reputation", { delta: number(rep) })}</p>
      </li>
    );
  }
  const ratings = (p.ratings ?? {}) as Record<string, number>;
  const questions = questionsFor(String(p.topic ?? ""), p.questions as string[] | undefined);
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-semibold text-accent">
          {String(p.headline ?? "") || t("interview.headline", { name, topic })}
        </span>
        {p.wire === true && <Badge>{t("dashboard.newsWire")}</Badge>}
        <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
      </div>
      <p className="text-xs italic text-muted">{questions.join(" ")}</p>
      <p className="border-l-2 border-accent/40 pl-3">„{String(p.answer ?? "")}“</p>
      <div className="flex flex-wrap gap-1 text-xs">
        {Object.entries(ratings).map(([k, v]) => (
          <Badge key={k}>
            {label(`interview.scales.${k}`, k)} {number(v)}/10
          </Badge>
        ))}
        <Badge tone={rep > 0 ? "good" : rep < 0 ? "bad" : "neutral"}>
          {t("interview.reputation", { delta: `${rep > 0 ? "+" : ""}${number(rep)}` })}
        </Badge>
      </div>
    </li>
  );
}

function VerdictNews({ e, when }: { e: GameEvent; when: (tick: number) => string }) {
  const { t, label, credits } = useI18n();
  const p = e.payload;
  const vars = {
    plaintiff: String(p.plaintiff ?? ""),
    defendant: String(p.defendant ?? ""),
    kind: label(`court.kinds.${p.kind}`, String(p.kind ?? "")),
    damages: credits(Math.abs(Number(p.damages ?? 0))),
  };
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-semibold text-warn">{t("court.newsHeadline", vars)}</span>
        {p.wire === true && <Badge>{t("dashboard.newsWire")}</Badge>}
        <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
      </div>
      <p className="border-l-2 border-warn/40 pl-3">
        {String(p.text ?? "") ||
          label(`court.verdictText.${p.verdict}`, String(p.verdict ?? ""), vars)}
      </p>
      <p className="text-xs text-muted">
        {label(`court.verdicts.${p.verdict}`, String(p.verdict ?? ""))}
      </p>
    </li>
  );
}

function PressNews({ e, when }: { e: GameEvent; when: (tick: number) => string }) {
  const { t, number } = useI18n();
  const d = useDescribe();
  const p = e.payload;
  const rated = e.kind === "release_rated";
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-semibold text-good">
          {rated ? t("press.reactionTo", { name: String(p.name ?? "") }) : String(p.name ?? "")}
        </span>
        {rated && p.wire === true && <Badge>{t("dashboard.newsWire")}</Badge>}
        <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
      </div>
      {rated ? (
        <>
          {p.reaction ? (
            <p className="border-l-2 border-good/40 pl-3">{String(p.reaction)}</p>
          ) : null}
          <p className="text-xs text-muted">
            {t("press.rating", {
              credibility: number(Number(p.credibility ?? 0)),
              hype: number(Number(p.hype ?? 0)),
              item: d.item(String(p.item ?? "")),
              effect: number(Number(p.bps ?? 0) / 100),
            })}
          </p>
        </>
      ) : (
        <p className="border-l-2 border-good/40 pl-3">
          {t("press.release", { text: String(p.text ?? "") })}
        </p>
      )}
    </li>
  );
}

function WorldEventNews({ e, when }: { e: GameEvent; when: (tick: number) => string }) {
  const { t, label, number } = useI18n();
  const d = useDescribe();
  const p = e.payload;
  const kind = String(p.kind ?? "");
  const vars = {
    item: p.item ? d.item(String(p.item)) : "",
    percent: number(Math.abs(Number(p.percent ?? 0))),
    days: number(Number(p.days ?? 0)),
  };
  const headline = String(p.headline ?? "") || label(`worldEvents.${kind}.headline`, kind, vars);
  const text = String(p.text ?? "") || label(`worldEvents.${kind}.text`, kind, vars);
  return (
    <li className="space-y-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-semibold text-accent">{headline}</span>
        {p.wire === true && <Badge>{t("dashboard.newsWire")}</Badge>}
        <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
      </div>
      <p className="border-l-2 border-accent/40 pl-3">{text}</p>
      <p className="text-xs text-muted">
        {label(`worldEvents.${kind}.effect`, kind, vars)}
        {typeof p.start_tick === "number" &&
          ` ${t("dashboard.eventFrom", { when: when(p.start_tick) })}`}
      </p>
    </li>
  );
}

function News({ view }: { view: RoundView }) {
  const { t, label, credits, number } = useI18n();
  const d = useDescribe(view.buildings);
  const when = useWhen(view);
  if (view.news.length === 0 && !view.companies.some((c) => c.npc)) return null;
  return (
    <Card title={t("dashboard.newsTitle")} icon={<Newspaper className="size-4" />}>
      {view.news.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.newsEmpty")}</p>
      ) : (
        <ol className="space-y-3 text-sm">
          {view.news.map((e) =>
            e.kind === "world_event" ? (
              <WorldEventNews key={e.id} e={e} when={when} />
            ) : e.kind === "press_release" || e.kind === "release_rated" ? (
              <PressNews key={e.id} e={e} when={when} />
            ) : e.kind === "manipulation_noticed" ? (
              <li key={e.id} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-semibold text-hot">{String(e.payload.name ?? "")}</span>
                  <Badge>{t("dashboard.newsWire")}</Badge>
                  <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
                </div>
                <p className="border-l-2 border-hot/40 pl-3 italic">
                  {t("dashboard.newsQuote", {
                    text: label(
                      `manipulation.lines.${["calm", "framed", "principles"][e.id % 3]}`,
                      "",
                      { name: String(e.payload.name ?? "") },
                    ),
                  })}
                </p>
              </li>
            ) : e.kind.startsWith("consortium_") ? (
              <li key={e.id} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span
                    className={
                      e.kind === "consortium_betrayed" ? "font-semibold text-bad" : "font-semibold"
                    }
                  >
                    {label(`consortium.news.${e.kind}`, e.kind, {
                      consortium: String(e.payload.consortium ?? ""),
                      name: String(e.payload.name ?? e.payload.founder ?? ""),
                      amount: credits(Number(e.payload.amount ?? 0)),
                    })}
                  </span>
                  <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
                </div>
              </li>
            ) : e.kind === "campaign_started" ? (
              <li key={e.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-semibold">
                  {t("campaign.news", {
                    name: String(e.payload.name ?? ""),
                    item: d.item(String(e.payload.item ?? "")),
                    units: String(e.payload.units ?? ""),
                    days: String(e.payload.days ?? ""),
                  })}
                </span>
                <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
              </li>
            ) : e.kind === "megaproject_stage" || e.kind === "price_outlook" ? (
              <li key={e.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-semibold">
                  {e.kind === "megaproject_stage"
                    ? t("megaproject.news", {
                        name: String(e.payload.name ?? ""),
                        stage: String(e.payload.stage ?? ""),
                        of: String(e.payload.of ?? ""),
                      })
                    : t(
                        Number(e.payload.percent) > 0
                          ? "dashboard.outlookRise"
                          : "dashboard.outlookFall",
                        {
                          item: d.item(String(e.payload.item ?? "")),
                          bid: credits(Number(e.payload.bid ?? 0)),
                          outlook: credits(Number(e.payload.outlook ?? 0)),
                          hours: String(e.payload.hours ?? ""),
                        },
                      )}
                </span>
                <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
              </li>
            ) : e.kind === "takeover" ||
              e.kind === "takeover_notice" ||
              e.kind === "independence" ? (
              <li key={e.id} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-semibold text-hot">
                    {t(`shares.news.${e.kind}` as "shares.news.takeover", {
                      parent: String(e.payload.parent ?? e.payload.buyer ?? ""),
                      subsidiary: String(e.payload.subsidiary ?? e.payload.target ?? ""),
                      name: String(e.payload.name ?? ""),
                      held: String(e.payload.held ?? ""),
                    })}
                  </span>
                  <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
                </div>
              </li>
            ) : e.kind === "focus_chosen" ? (
              <li key={e.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-semibold">
                  {t("focus.news", {
                    name: String(e.payload.name ?? ""),
                    focus: label(`focus.names.${e.payload.focus}`, String(e.payload.focus)),
                  })}
                </span>
                <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
              </li>
            ) : e.kind.startsWith("tender_") ? (
              <li key={e.id} className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-semibold">
                  {label(`tender.news.${e.kind}`, e.kind, {
                    name: String(e.payload.name ?? ""),
                    item: d.item(String(e.payload.item ?? "")),
                    units: number(Number(e.payload.units ?? 0)),
                    delivered: number(Number(e.payload.delivered ?? 0)),
                    bids: number(Number(e.payload.bids ?? 0)),
                    price: credits(Number(e.payload.price ?? e.payload.max_price ?? 0)),
                  })}
                </span>
                <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
              </li>
            ) : e.kind === "gray_scandal" ? (
              <li key={e.id} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-semibold text-bad">
                    {t("gray.scandalHeadline", { name: String(e.payload.name ?? "") })}
                  </span>
                  <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
                </div>
                <p className="border-l-2 border-bad/40 pl-3">
                  {t("gray.scandalText", {
                    name: String(e.payload.name ?? ""),
                    units: String(e.payload.units ?? ""),
                    item: d.item(String(e.payload.item ?? "")),
                    real: d.item(String(e.payload.real ?? "")),
                  })}
                </p>
              </li>
            ) : e.kind === "interview_published" || e.kind === "interview_declined" ? (
              <InterviewNews key={e.id} e={e} when={when} />
            ) : e.kind === "verdict" ? (
              <VerdictNews key={e.id} e={e} when={when} />
            ) : e.kind === "antitrust_fine" ? (
              <li key={e.id} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-semibold text-bad">{t("dumping.headline")}</span>
                  <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
                </div>
                <p className="border-l-2 border-bad/40 pl-3">
                  {t("dumping.news", {
                    name: String(e.payload.name ?? ""),
                    fine: credits(Number(e.payload.fine ?? 0)),
                  })}
                </p>
              </li>
            ) : (
              <li key={e.id} className="space-y-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="font-semibold text-hot">{String(e.payload.name ?? "")}</span>
                  {e.payload.wire === true && <Badge>{t("dashboard.newsWire")}</Badge>}
                  <span className="font-mono text-xs text-muted">{when(e.tick)}</span>
                </div>
                <p className="border-l-2 border-hot/40 pl-3 italic">
                  {t("dashboard.newsQuote", { text: String(e.payload.text ?? "") })}
                </p>
              </li>
            ),
          )}
        </ol>
      )}
    </Card>
  );
}

function Log({ view, limit }: { view: RoundView; limit?: number }) {
  const { t } = useI18n();
  const d = useDescribe(view.buildings);
  const names = useMemo(() => new Map(view.companies.map((c) => [c.id, c.name])), [view.companies]);
  const when = useWhen(view);
  const events = limit ? view.events.slice(0, limit) : view.events;
  return (
    <Card title={t("dashboard.logTitle")} icon={<ScrollText className="size-4" />}>
      {events.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.logEmpty")}</p>
      ) : (
        <ol className="max-h-[32rem] space-y-2 overflow-y-auto pr-1 text-sm">
          {events.map((e) => (
            <li key={e.id} className="flex gap-3">
              <span className="shrink-0 whitespace-nowrap font-mono text-xs leading-5 text-muted">
                {when(e.tick)}
              </span>
              <span
                className={cx(
                  badEvents.has(e.kind) && "text-bad",
                  e.kind === "order_filled" && "text-good",
                )}
              >
                {d.event(e, names)}
              </span>
            </li>
          ))}
        </ol>
      )}
    </Card>
  );
}

function Rivals({ view }: { view: RoundView }) {
  const { t, label } = useI18n();
  const d = useDescribe();
  const rivals = view.companies.filter((c) => c.id !== view.company.id);
  return (
    <Card title={t("dashboard.rivalsTitle")} icon={<Swords className="size-4" />}>
      {rivals.length === 0 ? (
        <p className="text-sm text-muted">{t("dashboard.rivalsEmpty")}</p>
      ) : (
        <ul className="space-y-2 text-sm">
          {rivals.map((c) => (
            <li key={c.id} className="flex items-center justify-between gap-2">
              <span className="flex items-center gap-2 font-medium">
                {c.name} {c.bot && <Badge tone="hot">{t("dashboard.bot")}</Badge>}
                {c.npc && <Badge tone="accent">{t("dashboard.npc")}</Badge>}
                {c.llm && <Badge tone="accent">{t("dashboard.llm")}</Badge>}
              </span>
              <span className="text-muted">
                {d.archetype(c.archetype)}
                {c.focus && ` · ${label(`focus.names.${c.focus}`, c.focus)}`}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}

function Columns({ main, side }: { main: ReactNode; side: ReactNode }) {
  return (
    <div className="grid gap-6 lg:grid-cols-3">
      <div className="min-w-0 space-y-6 lg:col-span-2">{main}</div>
      <div className="min-w-0 space-y-6">{side}</div>
    </div>
  );
}

export function Round() {
  const { id = "" } = useParams();
  const { t, label, error: describeError } = useI18n();
  const path = `/api/rounds/${encodeURIComponent(id)}`;
  const view = useApi<RoundView>(path, 15);
  const [fetchedAt, setFetchedAt] = useState(() => Date.now());
  const [notice, setNotice] = useState<string | null>(null);
  const [search, setSearch] = useSearchParams();
  const tab: Tab = tabs.find((name) => name === search.get("tab")) ?? "overview";
  const setTab = (next: Tab) =>
    setSearch(next === "overview" ? {} : { tab: next }, { replace: true });
  const action = useAction();
  const d = useDescribe(view.data?.buildings);

  // A visit shows the summary from its first load; later polls would only show
  // what changed since then.
  const since = useRef<RoundView["since"] | undefined>(undefined);
  useEffect(() => {
    if (!view.data) return;
    setFetchedAt(Date.now());
    if (since.current === undefined) {
      since.current = view.data.since;
      api.post(`${path}/seen`, { tick: view.data.round.current_tick }).catch(() => {});
    }
  }, [view.data, path]);

  const act = useCallback<Act>(
    async (kind, params) => {
      setNotice(null);
      const result = await action.run(() =>
        api.post<{ instant: boolean }>(`${path}/actions`, { kind, params }),
      );
      if (!result) return false;
      const text = d.action(kind, params);
      setNotice(t(result.instant ? "dashboard.applied" : "dashboard.queued", { action: text }));
      await view.reload();
      return true;
    },
    [action.run, path, t, d, view.reload],
  );

  // Reload right after the next construction finishes, so it shows as ready
  // without waiting for the next poll.
  const nextReady = view.data?.buildings
    .filter((b) => !b.ready)
    .reduce((soonest, b) => Math.min(soonest, b.seconds_left), Number.POSITIVE_INFINITY);
  const running = view.data?.round.status === "running";
  useEffect(() => {
    if (!running || nextReady === undefined || !Number.isFinite(nextReady)) return;
    const timer = window.setTimeout(() => void view.reload(), (nextReady + 1) * 1000);
    return () => window.clearTimeout(timer);
  }, [running, nextReady, view.reload]);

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
  const summary = since.current;
  const queue = <Queue view={data} withdraw={withdraw} />;
  return (
    <>
      <StatusBar view={data} fetchedAt={fetchedAt} />
      {data.round.status === "finished" && (
        <Link
          to={`/round/${data.round.id}/results`}
          className="flex items-center justify-center gap-2 rounded-md border border-hot/50 bg-hot/10 px-4 py-3 font-semibold text-hot shadow-glow-hot"
        >
          <Trophy className="size-5" />
          {t("results.finished")} {t("results.show")} →
        </Link>
      )}
      <TabBar tab={tab} setTab={setTab} />
      {(notice || action.error) && (
        <div className="sticky top-44 z-10">
          {action.error ? (
            <Alert>{label(`errors.${action.error}`, d.reason(action.error))}</Alert>
          ) : (
            <Alert tone="good">{notice}</Alert>
          )}
        </div>
      )}
      {tab === "overview" && <FirstSteps view={data} go={setTab} />}
      {tab === "overview" && data.focus.open && <Focus view={data} act={act} />}
      {tab === "overview" && <Flow view={data} />}
      {tab === "overview" && (
        <Columns
          main={
            <>
              {summary && <Since since={summary} view={data} />}
              <Interview view={data} act={act} />
              <Standing view={data} />
              <Advisor view={data} />
              <Hints view={data} act={act} goMarket={() => setTab("market")} />
              <News view={data} />
            </>
          }
          side={
            <>
              <Constructions view={data} act={act} fetchedAt={fetchedAt} />
              {data.queued.length > 0 && queue}
              <Costs view={data} />
              <Log view={data} limit={8} />
            </>
          }
        />
      )}
      {(tab === "plant" || tab === "market") && data.queued.length > 0 && queue}
      {tab === "plant" && <Buildings view={data} act={act} fetchedAt={fetchedAt} />}
      {tab === "plant" && <Research view={data} act={act} fetchedAt={fetchedAt} />}
      {tab === "plant" && <Megaproject view={data} act={act} fetchedAt={fetchedAt} />}
      {tab === "market" && <Market view={data} act={act} />}
      {tab === "market" && <Campaigns view={data} act={act} />}
      {tab === "market" && <Rumors view={data} act={act} />}
      {tab === "market" && <Gray view={data} act={act} />}
      {tab === "contracts" && <Tenders view={data} act={act} />}
      {tab === "contracts" && <Contracts view={data} act={act} />}
      {tab === "courier" && <Courier roundId={data.round.id} />}
      {tab === "company" && (
        <Columns
          main={
            <>
              <Focus view={data} act={act} />
              <Staff view={data} act={act} />
              <PressRelease view={data} act={act} />
              <Log view={data} />
            </>
          }
          side={
            <>
              <Costs view={data} />
              <Loans view={data} act={act} />
              <Espionage view={data} act={act} />
              <Court view={data} act={act} />
              <Shares view={data} act={act} />
              <Consortium view={data} act={act} />
              <Rivals view={data} />
            </>
          }
        />
      )}
    </>
  );
}
