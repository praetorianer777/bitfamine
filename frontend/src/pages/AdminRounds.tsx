import { type FormEvent, useState } from "react";
import { Link } from "react-router";
import { api } from "../api";
import { Alert, Badge, Button, Card, Field, Input, Loading, Select } from "../components/ui";
import type { RoundSummary } from "../game/types";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";
import { statusTone } from "./Home";

type Persona = { key: string; name: string };
type Backend = { name: string; model: string };
type LLMCompany = { id: number; name: string; npc: boolean; backend: string };
type RoundList = {
  rounds: RoundSummary[];
  now: number;
  strategies: string[];
  personas: Persona[];
  llm_styles: string[];
  speeds: number[];
  llm_on: boolean;
  llm_backends: Backend[];
};

function BackendOptions({ backends }: { backends: Backend[] }) {
  const { t } = useI18n();
  return (
    <>
      {backends.map((b) => (
        <option key={b.name} value={b.name}>
          {b.name === ""
            ? t("adminRounds.mainModel", { model: b.model || "–" })
            : `${b.name}${b.model ? ` · ${b.model}` : ""}`}
        </option>
      ))}
    </>
  );
}

function LLMModels({ round, backends }: { round: RoundSummary; backends: Backend[] }) {
  const { t, error: describeError } = useI18n();
  const list = useApi<{ companies: LLMCompany[] }>(`/api/admin/rounds/${round.id}/llm-models`);
  const { error, run } = useAction();

  async function choose(company: LLMCompany, backend: string) {
    if (
      await run(() =>
        api.put(`/api/admin/rounds/${round.id}/llm-models/${company.id}`, { backend }),
      )
    ) {
      await list.reload();
    }
  }

  const companies = list.data?.companies ?? [];
  if (companies.length === 0) return null;
  return (
    <details className="rounded-lg border border-rule/70 px-3 py-2">
      <summary className="cursor-pointer text-sm font-semibold">
        {t("adminRounds.models", { n: companies.length })}
      </summary>
      <p className="mt-2 text-xs text-muted">{t("adminRounds.modelsHint")}</p>
      <ul className="mt-2 space-y-2">
        {companies.map((c) => (
          <li key={c.id} className="flex flex-wrap items-center gap-2">
            <span className="w-56 truncate">{c.name}</span>
            <Badge>{c.npc ? t("adminRounds.modelNPC") : t("adminRounds.modelPlayer")}</Badge>
            <Select
              value={c.backend}
              onChange={(e) => choose(c, e.target.value)}
              aria-label={t("adminRounds.modelFor", { name: c.name })}
            >
              <BackendOptions backends={backends} />
            </Select>
          </li>
        ))}
      </ul>
      {(error || list.error) && <Alert>{describeError(error || list.error || "")}</Alert>}
    </details>
  );
}

const llmArchetypes = ["fab_startup", "module_assembler", "broker", "data_center"];

function AddLLMPlayer({
  round,
  styles,
  llmOn,
  backends,
  reload,
}: {
  round: RoundSummary;
  styles: string[];
  llmOn: boolean;
  backends: Backend[];
  reload: () => Promise<void>;
}) {
  const { t, label, error: describeError } = useI18n();
  const [archetype, setArchetype] = useState(llmArchetypes[0] ?? "");
  const [style, setStyle] = useState(styles[0] ?? "");
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const { busy, error, run } = useAction();

  async function submit(event: FormEvent) {
    event.preventDefault();
    const body = { name, archetype, style, model };
    if (await run(() => api.post(`/api/admin/rounds/${round.id}/llm-players`, body))) {
      setName("");
      await reload();
    }
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-wrap items-end gap-2"
      title={t("adminRounds.llmHint")}
    >
      <Select
        value={archetype}
        onChange={(e) => setArchetype(e.target.value)}
        aria-label={t("adminRounds.llmArchetype")}
      >
        {llmArchetypes.map((a) => (
          <option key={a} value={a}>
            {label(`game.archetypes.${a}`)}
          </option>
        ))}
      </Select>
      <Select
        value={style}
        onChange={(e) => setStyle(e.target.value)}
        aria-label={t("adminRounds.llmStyle")}
      >
        {styles.map((s) => (
          <option key={s} value={s}>
            {label(`adminRounds.llmStyles.${s}`)}
          </option>
        ))}
      </Select>
      {backends.length > 1 && (
        <Select
          value={model}
          onChange={(e) => setModel(e.target.value)}
          aria-label={t("adminRounds.llmModel")}
        >
          <BackendOptions backends={backends} />
        </Select>
      )}
      <Input
        value={name}
        onChange={(e) => setName(e.target.value)}
        maxLength={40}
        placeholder={t("adminRounds.botName")}
        aria-label={t("adminRounds.botName")}
        className="w-56"
      />
      <Button type="submit" variant="secondary" busy={busy}>
        {t("adminRounds.addLLM")}
      </Button>
      {!llmOn && <span className="text-xs text-warn">{t("adminRounds.llmOff")}</span>}
      {error && <Alert>{describeError(error)}</Alert>}
    </form>
  );
}

function AddNPC({
  round,
  personas,
  reload,
}: {
  round: RoundSummary;
  personas: Persona[];
  reload: () => Promise<void>;
}) {
  const { t, error: describeError } = useI18n();
  const [persona, setPersona] = useState(personas[0]?.key ?? "");
  const { busy, error, run } = useAction();

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (await run(() => api.post(`/api/admin/rounds/${round.id}/npcs`, { persona }))) {
      await reload();
    }
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-wrap items-end gap-2"
      title={t("adminRounds.npcHint")}
    >
      <Select
        value={persona}
        onChange={(e) => setPersona(e.target.value)}
        aria-label={t("adminRounds.npcPersona")}
      >
        {personas.map((p) => (
          <option key={p.key} value={p.key}>
            {p.name}
          </option>
        ))}
      </Select>
      <Button type="submit" variant="secondary" busy={busy}>
        {t("adminRounds.addNPC")}
      </Button>
      {error && <Alert>{describeError(error)}</Alert>}
    </form>
  );
}

function AddBot({
  round,
  strategies,
  reload,
}: {
  round: RoundSummary;
  strategies: string[];
  reload: () => Promise<void>;
}) {
  const { t, label, error: describeError } = useI18n();
  const [strategy, setStrategy] = useState(strategies[0] ?? "");
  const [name, setName] = useState("");
  const { busy, error, run } = useAction();

  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await run(() =>
      api.post(`/api/admin/rounds/${round.id}/bots`, { strategy, name }),
    );
    if (result) {
      setName("");
      await reload();
    }
  }

  return (
    <form
      onSubmit={submit}
      className="flex flex-wrap items-end gap-2"
      title={t("adminRounds.botHint")}
    >
      <Select
        value={strategy}
        onChange={(e) => setStrategy(e.target.value)}
        aria-label={t("adminRounds.botStrategy")}
      >
        {strategies.map((s) => (
          <option key={s} value={s}>
            {label(`adminRounds.strategies.${s}`)}
          </option>
        ))}
      </Select>
      <Input
        value={name}
        onChange={(e) => setName(e.target.value)}
        maxLength={40}
        placeholder={t("adminRounds.botName")}
        aria-label={t("adminRounds.botName")}
        className="w-56"
      />
      <Button type="submit" variant="secondary" busy={busy}>
        {t("adminRounds.addBot")}
      </Button>
      {error && <Alert>{describeError(error)}</Alert>}
    </form>
  );
}

function RoundRow({
  round,
  strategies,
  personas,
  styles,
  llmOn,
  backends,
  reload,
}: {
  round: RoundSummary;
  strategies: string[];
  personas: Persona[];
  styles: string[];
  llmOn: boolean;
  backends: Backend[];
  reload: () => Promise<void>;
}) {
  const { t, label, error: describeError } = useI18n();
  const [count, setCount] = useState("10");
  const [waitNPCs, setWaitNPCs] = useState(false);
  const { busy, error, run } = useAction();

  async function operate(op: string, body: unknown = {}) {
    await run(() => api.post(`/api/admin/rounds/${round.id}/${op}`, body));
    await reload();
  }

  async function finish() {
    if (!window.confirm(t("adminRounds.finishConfirm", { name: round.name }))) return;
    await operate("finish");
  }

  async function remove() {
    if (!window.confirm(t("adminRounds.deleteConfirm", { name: round.name }))) return;
    await run(() => api.delete(`/api/admin/rounds/${round.id}`));
    await reload();
  }

  const n = Number.parseInt(count, 10);
  return (
    <li className="space-y-3 py-4 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div>
          <span className="text-lg font-semibold">{round.name}</span>{" "}
          <span className="text-sm text-muted">
            #{round.id} · {t("rounds.players", { players: round.players, max: round.max_players })}{" "}
            · {t("adminRounds.tick", { tick: round.current_tick, total: round.total_ticks })} ·{" "}
            {t("rounds.tickEvery", { minutes: round.tick_minutes })}
            {round.speed > 1 && ` · ${t("rounds.speed", { speed: round.speed })}`}
          </span>
        </div>
        <Badge tone={statusTone[round.status]}>{label(`game.status.${round.status}`)}</Badge>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {round.status === "open" && (
          <Button busy={busy} onClick={() => operate("start")}>
            {t("adminRounds.start")}
          </Button>
        )}
        {round.status === "running" && (
          <>
            <Button variant="secondary" busy={busy} onClick={() => operate("pause")}>
              {t("adminRounds.pause")}
            </Button>
            <Input
              type="number"
              min={1}
              max={2000}
              value={count}
              onChange={(e) => setCount(e.target.value)}
              aria-label={t("adminRounds.advanceCount")}
              className="w-24"
            />
            <Button
              variant="secondary"
              busy={busy}
              disabled={!(n >= 1 && n <= 2000)}
              onClick={() => operate("advance", { count: n, wait_npcs: waitNPCs })}
              title={t("adminRounds.advanceHint")}
            >
              {t("adminRounds.advance")}
            </Button>
            <label
              className="flex items-center gap-2 text-sm text-muted"
              title={t("adminRounds.waitNPCsHint")}
            >
              <input
                type="checkbox"
                checked={waitNPCs}
                onChange={(e) => setWaitNPCs(e.target.checked)}
                className="accent-accent"
              />
              {t("adminRounds.waitNPCs")}
            </label>
          </>
        )}
        {round.status !== "open" && (
          <Link
            to={`/round/${round.id}/results`}
            className="rounded-lg border border-rule px-3 py-2 text-sm font-semibold hover:bg-card"
          >
            {t("results.show")}
          </Link>
        )}
        {round.status === "paused" && (
          <Button busy={busy} onClick={() => operate("resume")}>
            {t("adminRounds.resume")}
          </Button>
        )}
        {(round.status === "paused" || round.status === "finished") && round.current_tick > 0 && (
          <Button
            variant="secondary"
            busy={busy}
            onClick={() => window.confirm(t("adminRounds.rollbackConfirm")) && operate("rollback")}
          >
            {t("adminRounds.rollback")}
          </Button>
        )}
        {(round.status === "running" || round.status === "paused") && (
          <Button variant="secondary" busy={busy} onClick={finish}>
            {t("adminRounds.finish")}
          </Button>
        )}
        <Button variant="danger" busy={busy} onClick={remove}>
          {t("adminRounds.delete")}
        </Button>
      </div>
      {round.status === "open" && round.players < round.max_players && (
        <AddBot round={round} strategies={strategies} reload={reload} />
      )}
      {round.status === "open" && round.players < round.max_players && styles.length > 0 && (
        <AddLLMPlayer
          round={round}
          styles={styles}
          llmOn={llmOn}
          backends={backends}
          reload={reload}
        />
      )}
      {round.status === "open" && personas.length > 0 && (
        <AddNPC round={round} personas={personas} reload={reload} />
      )}
      {backends.length > 1 && round.status !== "finished" && (
        <LLMModels key={`${round.id}-${round.players}`} round={round} backends={backends} />
      )}
      {error && <Alert>{describeError(error)}</Alert>}
    </li>
  );
}

export function AdminRounds() {
  const { t, error: describeError } = useI18n();
  const list = useApi<RoundList>("/api/admin/rounds", 15);
  const [name, setName] = useState("");
  const [tickMinutes, setTickMinutes] = useState("15");
  const [days, setDays] = useState("35");
  const [speed, setSpeed] = useState("1");
  const [startNow, setStartNow] = useState(false);
  const { busy, error, run } = useAction();

  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await run(() =>
      api.post("/api/admin/rounds", {
        name,
        tick_minutes: Number.parseInt(tickMinutes, 10) || 0,
        days: Number.parseInt(days, 10) || 0,
        speed: Number.parseInt(speed, 10),
        start: startNow,
      }),
    );
    if (result) {
      setName("");
      await list.reload();
    }
  }

  return (
    <>
      <h1 className="text-2xl font-bold sm:text-3xl">{t("adminRounds.title")}</h1>
      <Card title={t("adminRounds.create")}>
        <form
          onSubmit={submit}
          className="grid gap-3 sm:grid-cols-[2fr_1fr_1fr_1fr_auto] sm:items-end"
        >
          <Field label={t("adminRounds.name")}>
            <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={60} required />
          </Field>
          <Field label={t("adminRounds.tickMinutes")}>
            <Input
              type="number"
              min={1}
              max={1440}
              value={tickMinutes}
              onChange={(e) => setTickMinutes(e.target.value)}
              required
            />
          </Field>
          <Field label={t("adminRounds.days")}>
            <Input
              type="number"
              min={1}
              max={365}
              value={days}
              onChange={(e) => setDays(e.target.value)}
              required
            />
          </Field>
          <Field label={t("adminRounds.speed")}>
            <Select value={speed} onChange={(e) => setSpeed(e.target.value)}>
              {(list.data?.speeds ?? [1]).map((s) => (
                <option key={s} value={s}>
                  {s}×
                </option>
              ))}
            </Select>
          </Field>
          <Button type="submit" busy={busy}>
            {t("adminRounds.create")}
          </Button>
          <p className="text-xs text-muted sm:col-span-5">{t("adminRounds.speedHint")}</p>
          <label className="flex items-center gap-2 text-sm text-muted sm:col-span-5">
            <input
              type="checkbox"
              checked={startNow}
              onChange={(e) => setStartNow(e.target.checked)}
              className="accent-accent"
            />
            {t("adminRounds.startNow")}
          </label>
        </form>
        {error && (
          <div className="mt-3">
            <Alert>{describeError(error)}</Alert>
          </div>
        )}
      </Card>
      <Card>
        {list.loading && <Loading />}
        {list.error && <Alert>{describeError(list.error)}</Alert>}
        {list.data?.rounds.length === 0 && <p className="text-muted">{t("adminRounds.empty")}</p>}
        <ul className="divide-y divide-rule/70">
          {list.data?.rounds.map((round) => (
            <RoundRow
              key={round.id}
              round={round}
              strategies={list.data?.strategies ?? []}
              personas={list.data?.personas ?? []}
              styles={list.data?.llm_styles ?? []}
              llmOn={list.data?.llm_on ?? false}
              backends={list.data?.llm_backends ?? []}
              reload={list.reload}
            />
          ))}
        </ul>
        <p className="mt-4 text-xs text-muted">{t("adminRounds.advanceHint")}</p>
      </Card>
    </>
  );
}
