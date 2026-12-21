import { Bot, ChevronDown, ChevronRight, Cpu } from "lucide-react";
import { useEffect, useState } from "react";
import { api } from "../api";
import { Alert, Badge, Button, Card, cx, Loading, Select, type Tone } from "../components/ui";
import { useApi } from "../hooks";
import { useI18n } from "../i18n";
import { LLMBackends } from "./LLMBackends";

type Call = {
  id: number;
  job_id: number;
  kind: string;
  round_id: number;
  subject_id: number;
  job_status: string;
  model: string;
  output: string;
  error: string;
  rejected: string;
  prompt_tokens: number;
  completion_tokens: number;
  duration_ms: number;
  created_at: number;
  company: string;
};

type Stats = {
  calls: number;
  failed: number;
  rejected: number;
  avg_ms: number;
  max_ms: number;
  prompt_tokens: number;
  cached_tokens: number;
  completion_tokens: number;
  prompt_per_second: number;
  output_per_second: number;
  jobs: Record<string, Record<string, number>>;
};

type Log = {
  llm_on: boolean;
  model: string;
  stats: Stats;
  calls: Call[];
  rounds: { id: number; name: string }[];
};

type Detail = {
  call: Call & {
    prompt_hash: string;
    params: Record<string, unknown>;
    messages: { role: string; content: string }[];
    schema: unknown;
    last_error: string;
  };
  company: string;
};

const jobStatuses = ["done", "fallback", "failed", "pending", "running"];
const statusTone: Record<string, Tone> = {
  done: "good",
  fallback: "warn",
  failed: "bad",
  pending: "neutral",
  running: "accent",
};

/** Pulls the human part out of a reply: a player's plan or an NPC's statement. */
function summary(output: string): string {
  try {
    const reply = JSON.parse(output) as { plan?: string; statement?: string; action?: string };
    return reply.plan ?? reply.statement ?? reply.action ?? output;
  } catch {
    return output;
  }
}

function pretty(text: string): string {
  try {
    return JSON.stringify(JSON.parse(text), null, 2);
  } catch {
    return text;
  }
}

function Tile({ label, value, tone }: { label: string; value: string; tone?: Tone }) {
  return (
    <div className="min-w-0 rounded-lg border border-rule bg-paper/40 p-3">
      <div className="font-display text-[0.65rem] tracking-widest text-muted uppercase">
        {label}
      </div>
      <div
        className={cx(
          "mt-1 truncate font-mono text-lg",
          tone === "bad" && "text-bad",
          tone === "warn" && "text-warn",
        )}
      >
        {value}
      </div>
    </div>
  );
}

function CallRow({ call }: { call: Call }) {
  const { t, label, number, dateTime } = useI18n();
  const [open, setOpen] = useState(false);
  const [detail, setDetail] = useState<Detail | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open || detail) return;
    api
      .get<Detail>(`/api/admin/llm/calls/${call.id}`)
      .then(setDetail)
      .catch(() => setError("internal"));
  }, [open, detail, call.id]);

  const problem = call.error || call.rejected;
  return (
    <li className="py-3">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex w-full min-w-0 items-start gap-2 text-left"
        aria-expanded={open}
      >
        {open ? (
          <ChevronDown className="mt-0.5 size-4 shrink-0 text-muted" />
        ) : (
          <ChevronRight className="mt-0.5 size-4 shrink-0 text-muted" />
        )}
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
            <span className="font-semibold">{call.company || `#${call.subject_id}`}</span>
            <Badge>{label(`llmLog.kinds.${call.kind}`, call.kind)}</Badge>
            {call.error ? (
              <Badge tone="bad">{t("llmLog.failed")}</Badge>
            ) : call.rejected ? (
              <Badge tone="warn">{t("llmLog.rejected")}</Badge>
            ) : (
              <Badge tone="good">{t("llmLog.ok")}</Badge>
            )}
            <Badge tone={statusTone[call.job_status]}>
              {label(`llmLog.status.${call.job_status}`)}
            </Badge>
            <span className="font-mono text-xs text-muted">
              {dateTime(call.created_at)} · {number(call.duration_ms)} ms ·{" "}
              {t("llmLog.tokens", {
                prompt: number(call.prompt_tokens),
                completion: number(call.completion_tokens),
              })}
            </span>
          </div>
          <p className={cx("text-sm break-words", problem ? "text-muted" : "")}>
            {call.error || summary(call.output) || "–"}
          </p>
          {call.rejected && (
            <p className="text-xs text-warn">
              {t("llmLog.rejectedBecause", { reason: call.rejected })}
            </p>
          )}
        </div>
      </button>
      {open && (
        <div className="mt-3 space-y-3 pl-6">
          {error && <Alert>{t("errors.internal")}</Alert>}
          {!detail && !error && <Loading />}
          {detail && (
            <>
              <p className="font-mono text-xs break-all text-muted">
                {t("llmLog.meta", {
                  round: detail.call.round_id,
                  job: detail.call.job_id,
                  model: detail.call.model || "–",
                  hash: detail.call.prompt_hash.slice(0, 12),
                })}
              </p>
              {detail.call.last_error && (
                <p className="text-xs text-muted">
                  {t("llmLog.jobError", { reason: detail.call.last_error })}
                </p>
              )}
              {detail.call.messages.map((m) => (
                <div key={m.role}>
                  <div className="font-display text-[0.65rem] tracking-widest text-muted uppercase">
                    {label(`llmLog.roles.${m.role}`, m.role)}
                  </div>
                  <pre className="mt-1 max-h-80 overflow-auto rounded-lg border border-rule bg-paper/60 p-3 font-mono text-xs whitespace-pre-wrap">
                    {m.content}
                  </pre>
                </div>
              ))}
              <div>
                <div className="font-display text-[0.65rem] tracking-widest text-muted uppercase">
                  {t("llmLog.output")}
                </div>
                <pre className="mt-1 max-h-80 overflow-auto rounded-lg border border-accent/40 bg-paper/60 p-3 font-mono text-xs whitespace-pre-wrap">
                  {pretty(detail.call.output) || "–"}
                </pre>
              </div>
              {detail.call.schema != null && (
                <details>
                  <summary className="cursor-pointer text-xs text-muted">
                    {t("llmLog.schema")}
                  </summary>
                  <pre className="mt-1 max-h-80 overflow-auto rounded-lg border border-rule bg-paper/60 p-3 font-mono text-xs whitespace-pre-wrap">
                    {JSON.stringify(detail.call.schema, null, 2)}
                  </pre>
                </details>
              )}
            </>
          )}
        </div>
      )}
    </li>
  );
}

export function AdminLLM() {
  const { t, label, number, error: describeError } = useI18n();
  const [round, setRound] = useState("");
  const [kind, setKind] = useState("");
  const [problems, setProblems] = useState(false);
  const [older, setOlder] = useState<{ query: string; calls: Call[] }>({ query: "", calls: [] });
  const [loadingMore, setLoadingMore] = useState(false);

  const params = new URLSearchParams();
  if (round) params.set("round", round);
  if (kind) params.set("kind", kind);
  if (problems) params.set("problems", "1");
  const query = params.toString();
  const log = useApi<Log>(`/api/admin/llm?${query}`, 20);

  const calls = [...(log.data?.calls ?? []), ...(older.query === query ? older.calls : [])];
  const last = calls[calls.length - 1];

  async function loadMore() {
    if (!last) return;
    setLoadingMore(true);
    try {
      const more = await api.get<Log>(`/api/admin/llm?${query}&before=${last.id}`);
      setOlder((prev) => ({
        query,
        calls: [...(prev.query === query ? prev.calls : []), ...more.calls],
      }));
    } finally {
      setLoadingMore(false);
    }
  }

  const stats = log.data?.stats;
  return (
    <>
      <h1 className="text-2xl font-bold sm:text-3xl">{t("llmLog.title")}</h1>
      <LLMBackends />
      {log.error && <Alert>{describeError(log.error)}</Alert>}
      {log.loading && !log.data && <Loading />}
      {log.data && stats && (
        <>
          <Card
            title={t("llmLog.overview")}
            icon={<Cpu className="size-4" />}
            actions={
              <Badge tone={log.data.llm_on ? "good" : "warn"}>
                {log.data.llm_on ? t("llmLog.on") : t("llmLog.off")}
              </Badge>
            }
          >
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-9">
              <Tile label={t("llmLog.calls")} value={number(stats.calls)} />
              <Tile label={t("llmLog.avg")} value={`${number(stats.avg_ms)} ms`} />
              <Tile label={t("llmLog.max")} value={`${number(stats.max_ms)} ms`} />
              <Tile
                label={t("llmLog.failedCount")}
                value={number(stats.failed)}
                tone={stats.failed > 0 ? "bad" : undefined}
              />
              <Tile
                label={t("llmLog.rejectedCount")}
                value={number(stats.rejected)}
                tone={stats.rejected > 0 ? "warn" : undefined}
              />
              <Tile
                label={t("llmLog.tokenTotal")}
                value={`${number(stats.prompt_tokens)} / ${number(stats.completion_tokens)}`}
              />
              <Tile
                label={t("llmLog.cached")}
                value={`${number(stats.prompt_tokens ? Math.round((100 * stats.cached_tokens) / stats.prompt_tokens) : 0)} %`}
              />
              <Tile
                label={t("llmLog.promptSpeed")}
                value={
                  stats.prompt_per_second
                    ? t("llmLog.perSecond", { n: number(stats.prompt_per_second) })
                    : "–"
                }
              />
              <Tile
                label={t("llmLog.outputSpeed")}
                value={
                  stats.output_per_second
                    ? t("llmLog.perSecond", { n: number(stats.output_per_second) })
                    : "–"
                }
              />
            </div>
            {Object.keys(stats.jobs).length > 0 && (
              <div className="mt-4 overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="text-left text-xs text-muted">
                      <th className="py-1 pr-4 font-normal">{t("llmLog.jobKind")}</th>
                      {jobStatuses.map((s) => (
                        <th key={s} className="py-1 pr-4 text-right font-normal">
                          {label(`llmLog.status.${s}`)}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {Object.entries(stats.jobs).map(([k, counts]) => (
                      <tr key={k} className="border-t border-rule/60">
                        <td className="py-1 pr-4">{label(`llmLog.kinds.${k}`, k)}</td>
                        {jobStatuses.map((s) => (
                          <td key={s} className="py-1 pr-4 text-right font-mono">
                            {number(counts[s] ?? 0)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
                <p className="mt-2 text-xs text-muted">{t("llmLog.fallbackHint")}</p>
              </div>
            )}
          </Card>
          <Card title={t("llmLog.callsTitle")} icon={<Bot className="size-4" />}>
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <Select
                value={round}
                onChange={(e) => setRound(e.target.value)}
                aria-label={t("llmLog.round")}
              >
                <option value="">{t("llmLog.allRounds")}</option>
                {log.data.rounds.map((r) => (
                  <option key={r.id} value={r.id}>
                    #{r.id} {r.name}
                  </option>
                ))}
              </Select>
              <Select
                value={kind}
                onChange={(e) => setKind(e.target.value)}
                aria-label={t("llmLog.jobKind")}
              >
                <option value="">{t("llmLog.allKinds")}</option>
                <option value="player_turn">{label("llmLog.kinds.player_turn")}</option>
                <option value="npc_turn">{label("llmLog.kinds.npc_turn")}</option>
              </Select>
              <label className="flex items-center gap-2 text-sm text-muted">
                <input
                  type="checkbox"
                  checked={problems}
                  onChange={(e) => setProblems(e.target.checked)}
                  className="accent-accent"
                />
                {t("llmLog.onlyProblems")}
              </label>
            </div>
            {calls.length === 0 ? (
              <p className="text-sm text-muted">{t("llmLog.empty")}</p>
            ) : (
              <ul className="divide-y divide-rule/60">
                {calls.map((c) => (
                  <CallRow key={c.id} call={c} />
                ))}
              </ul>
            )}
            {calls.length > 0 && calls.length % 50 === 0 && (
              <div className="mt-3">
                <Button variant="secondary" size="sm" busy={loadingMore} onClick={loadMore}>
                  {t("llmLog.more")}
                </Button>
              </div>
            )}
          </Card>
        </>
      )}
    </>
  );
}
