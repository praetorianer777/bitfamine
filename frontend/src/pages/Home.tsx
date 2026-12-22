import { type FormEvent, useState } from "react";
import { Link, useNavigate } from "react-router";
import { api } from "../api";
import { Notifications } from "../components/Notifications";
import { Alert, Badge, Button, Card, Field, Input, Loading, Select } from "../components/ui";
import { useDescribe } from "../game/describe";
import type { RoundStatus, RoundSummary } from "../game/types";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";
import { useSession } from "../session";

type RoundList = { rounds: RoundSummary[]; archetypes: string[] };

export const statusTone: Record<RoundStatus, "good" | "warn" | "accent" | "neutral"> = {
  open: "accent",
  running: "good",
  paused: "warn",
  finished: "neutral",
};

function JoinForm({ round, archetypes }: { round: RoundSummary; archetypes: string[] }) {
  const { t, label, error: describeError } = useI18n();
  const { archetype: archetypeLabel } = useDescribe();
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [archetype, setArchetype] = useState(archetypes[0] ?? "");
  const { busy, error, run } = useAction();

  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await run(() =>
      api.post(`/api/rounds/${round.id}/join`, { company_name: name, archetype }),
    );
    if (result) navigate(`/round/${round.id}`);
  }

  return (
    <form onSubmit={submit} className="mt-4 grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end">
      <Field label={t("rounds.companyName")}>
        <Input
          value={name}
          onChange={(e) => setName(e.target.value)}
          minLength={3}
          maxLength={40}
          required
        />
      </Field>
      <Field label={t("rounds.archetype")}>
        <Select value={archetype} onChange={(e) => setArchetype(e.target.value)}>
          {archetypes.map((a) => (
            <option key={a} value={a}>
              {archetypeLabel(a)}
            </option>
          ))}
        </Select>
      </Field>
      <Button type="submit" busy={busy}>
        {t("rounds.join")}
      </Button>
      {archetype && (
        <p className="text-sm text-muted sm:col-span-3">
          {label(`game.archetypeInfo.${archetype}`)}
        </p>
      )}
      {error && (
        <div className="sm:col-span-3">
          <Alert>{describeError(error)}</Alert>
        </div>
      )}
    </form>
  );
}

function RoundCard({ round, archetypes }: { round: RoundSummary; archetypes: string[] }) {
  const { t, label } = useI18n();
  const days = Math.round(round.total_ticks / round.ticks_per_day);
  const day = Math.floor(round.current_tick / round.ticks_per_day) + 1;
  return (
    <article className="border-b border-rule/70 py-4 first:pt-0 last:border-0 last:pb-0">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-xl font-semibold">{round.name}</h3>
        <Badge tone={statusTone[round.status]}>{label(`game.status.${round.status}`)}</Badge>
      </div>
      <p className="mt-1 text-sm text-muted">
        {t("rounds.players", { players: round.players, max: round.max_players })} ·{" "}
        {t("rounds.length", { count: days })} ·{" "}
        {t("rounds.tickEvery", { minutes: round.tick_minutes })}
        {round.status !== "open" && (
          <> · {t("rounds.progress", { day: Math.min(day, days), days })}</>
        )}
      </p>
      {round.status === "finished" ? (
        <div className="mt-3 flex flex-wrap gap-2">
          <Link
            to={`/round/${round.id}/results`}
            className="inline-flex rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-paper hover:bg-accent-strong hover:shadow-glow"
          >
            {t("results.show")}
          </Link>
          {round.company_id > 0 && (
            <Link
              to={`/round/${round.id}`}
              className="inline-flex rounded-lg border border-rule px-4 py-2 text-sm font-semibold hover:bg-card"
            >
              {t("rounds.open")}
            </Link>
          )}
        </div>
      ) : round.company_id ? (
        <Link
          to={`/round/${round.id}`}
          className="mt-3 inline-flex rounded-lg bg-accent px-4 py-2 text-sm font-semibold text-paper hover:bg-accent-strong hover:shadow-glow"
        >
          {t("rounds.open")}
        </Link>
      ) : round.status === "open" ? (
        <JoinForm round={round} archetypes={archetypes} />
      ) : (
        <p className="mt-2 text-sm text-muted">{t("rounds.underway")}</p>
      )}
    </article>
  );
}

export function Home() {
  const { t, label, error: describeError } = useI18n();
  const { account } = useSession();
  const list = useApi<RoundList>("/api/rounds", 30);

  return (
    <>
      <div>
        <h1 className="text-2xl font-bold sm:text-3xl">
          {t("home.welcome", { login: account?.login ?? "" })}
        </h1>
        <p className="mt-2 max-w-2xl text-muted">{t("home.intro")}</p>
      </div>
      <div className="grid gap-6 lg:grid-cols-3">
        <Card title={t("rounds.title")} className="lg:col-span-2">
          {list.loading && <Loading />}
          {list.error && <Alert>{describeError(list.error)}</Alert>}
          {list.data?.rounds.length === 0 && <p className="text-muted">{t("home.noRounds")}</p>}
          {list.data?.rounds.map((round) => (
            <RoundCard key={round.id} round={round} archetypes={list.data?.archetypes ?? []} />
          ))}
        </Card>
        <div className="space-y-6">
          <Notifications />
          <Card title={t("rounds.archetypesTitle")}>
            <dl className="space-y-3 text-sm">
              {(list.data?.archetypes ?? []).map((a) => (
                <div key={a}>
                  <dt className="font-semibold">{label(`game.archetypes.${a}`)}</dt>
                  <dd className="text-muted">{label(`game.archetypeInfo.${a}`)}</dd>
                </div>
              ))}
            </dl>
          </Card>
        </div>
      </div>
    </>
  );
}
