import { Check, Server, X } from "lucide-react";
import { type FormEvent, useState } from "react";
import { api } from "../api";
import { Alert, Badge, Button, Card, Field, Input, Loading } from "../components/ui";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";

type Backend = {
  name: string;
  url: string;
  model: string;
  slots: number;
  timeout_seconds: number;
  thinking: string[];
  configured: boolean;
  has_key: boolean;
};

type List = {
  backends: Backend[];
  job_kinds: string[];
  max_slots: number;
  default_timeout: number;
};

type TestResult =
  { ok: true; headline: string; model: string; ms: number } | { ok: false; problem: string };

type Draft = {
  name: string;
  url: string;
  key: string;
  model: string;
  slots: number;
  timeout: number;
  thinking: string[];
};

const openRouterURL = "https://openrouter.ai/api";

function BackendForm({
  list,
  editing,
  onDone,
}: {
  list: List;
  editing: Backend | null;
  onDone: () => void;
}) {
  const { t, label, error: describeError } = useI18n();
  const [draft, setDraft] = useState<Draft>(() =>
    editing
      ? {
          name: editing.name,
          url: editing.url,
          key: "",
          model: editing.model,
          slots: editing.slots,
          timeout: editing.timeout_seconds,
          thinking: editing.thinking,
        }
      : {
          name: "",
          url: "",
          key: "",
          model: "",
          slots: 1,
          timeout: list.default_timeout,
          thinking: [],
        },
  );
  const save = useAction();
  const set = (patch: Partial<Draft>) => setDraft((d) => ({ ...d, ...patch }));

  async function submit(e: FormEvent) {
    e.preventDefault();
    const done = await save.run(() =>
      api.put(`/api/admin/llm-backends/${encodeURIComponent(draft.name.trim().toLowerCase())}`, {
        url: draft.url,
        key: draft.key,
        model: draft.model,
        slots: draft.slots,
        timeout_seconds: draft.timeout,
        thinking: draft.thinking,
      }),
    );
    if (done) onDone();
  }

  return (
    <form onSubmit={submit} className="mt-4 space-y-3 rounded-lg border border-rule p-3">
      <h3 className="font-semibold">
        {editing ? t("llmBackends.editTitle", { name: editing.name }) : t("llmBackends.addTitle")}
      </h3>
      {save.error && <Alert>{describeError(save.error)}</Alert>}
      <div className="grid gap-3 sm:grid-cols-2">
        <Field label={t("llmBackends.name")} hint={t("llmBackends.nameHint")}>
          <Input
            value={draft.name}
            onChange={(e) => set({ name: e.target.value })}
            disabled={editing !== null}
            required
            maxLength={32}
            placeholder="openrouter-claude"
          />
        </Field>
        <Field label={t("llmBackends.model")} hint={t("llmBackends.modelHint")}>
          <Input
            value={draft.model}
            onChange={(e) => set({ model: e.target.value })}
            placeholder="qwen/qwen4-35b-a3b"
          />
        </Field>
        <Field
          label={t("llmBackends.url")}
          hint={
            <button
              type="button"
              className="text-accent hover:underline"
              onClick={() => set({ url: openRouterURL })}
            >
              {t("llmBackends.useOpenRouter")}
            </button>
          }
        >
          <Input
            value={draft.url}
            onChange={(e) => set({ url: e.target.value })}
            required
            inputMode="url"
            placeholder={openRouterURL}
          />
        </Field>
        <Field
          label={t("llmBackends.key")}
          hint={editing?.has_key ? t("llmBackends.keyKept") : t("llmBackends.keyHint")}
        >
          <Input
            type="password"
            autoComplete="off"
            value={draft.key}
            onChange={(e) => set({ key: e.target.value })}
            placeholder={editing?.has_key ? "••••••••" : ""}
          />
        </Field>
        <Field label={t("llmBackends.slots")} hint={t("llmBackends.slotsHint")}>
          <Input
            type="number"
            min={1}
            max={list.max_slots}
            value={draft.slots}
            onChange={(e) => set({ slots: Number(e.target.value) })}
          />
        </Field>
        <Field label={t("llmBackends.timeout")}>
          <Input
            type="number"
            min={10}
            max={600}
            value={draft.timeout}
            onChange={(e) => set({ timeout: Number(e.target.value) })}
          />
        </Field>
      </div>
      <fieldset>
        <legend className="text-xs font-medium uppercase tracking-wider text-muted">
          {t("llmBackends.thinking")}
        </legend>
        <p className="text-xs text-muted">{t("llmBackends.thinkingHint")}</p>
        <div className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
          {list.job_kinds.map((k) => (
            <label key={k} className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                className="accent-accent"
                checked={draft.thinking.includes(k)}
                onChange={(e) =>
                  set({
                    thinking: e.target.checked
                      ? [...draft.thinking, k]
                      : draft.thinking.filter((x) => x !== k),
                  })
                }
              />
              {label(`llmLog.kinds.${k}`, k)}
            </label>
          ))}
        </div>
      </fieldset>
      <div className="flex gap-2">
        <Button type="submit" busy={save.busy}>
          {t("llmBackends.save")}
        </Button>
        <Button variant="ghost" onClick={onDone}>
          {t("llmBackends.cancel")}
        </Button>
      </div>
    </form>
  );
}

function BackendRow({
  backend,
  onEdit,
  onDeleted,
}: {
  backend: Backend;
  onEdit: () => void;
  onDeleted: () => void;
}) {
  const { t, number, error: describeError } = useI18n();
  const [result, setResult] = useState<TestResult | null>(null);
  const test = useAction();
  const remove = useAction();
  const failure = test.error ?? remove.error;

  async function runTest() {
    setResult(null);
    const r = await test.run(() =>
      api.post<TestResult>(`/api/admin/llm-backends/${encodeURIComponent(backend.name)}/test`),
    );
    if (r) setResult(r);
  }

  async function runDelete() {
    if (!window.confirm(t("llmBackends.deleteConfirm", { name: backend.name }))) return;
    const done = await remove.run(() =>
      api.delete(`/api/admin/llm-backends/${encodeURIComponent(backend.name)}`),
    );
    if (done) onDeleted();
  }

  return (
    <li className="space-y-2 py-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono font-semibold">{backend.name}</span>
        <span className="min-w-0 break-all text-sm text-muted">
          {backend.model || t("llmBackends.noModel")}
        </span>
        {backend.configured && <Badge>{t("llmBackends.configured")}</Badge>}
        {backend.has_key && <Badge tone="good">{t("llmBackends.hasKey")}</Badge>}
        <Badge tone="accent">{t("llmBackends.slotCount", { n: backend.slots })}</Badge>
      </div>
      {backend.url && <p className="break-all font-mono text-xs text-muted">{backend.url}</p>}
      <div className="flex flex-wrap gap-2">
        <Button variant="secondary" size="sm" busy={test.busy} onClick={runTest}>
          {t("llmBackends.test")}
        </Button>
        {!backend.configured && (
          <>
            <Button variant="secondary" size="sm" onClick={onEdit}>
              {t("llmBackends.edit")}
            </Button>
            <Button variant="danger" size="sm" busy={remove.busy} onClick={runDelete}>
              {t("llmBackends.delete")}
            </Button>
          </>
        )}
      </div>
      {failure && <Alert>{describeError(failure)}</Alert>}
      {result?.ok === true && (
        <p className="flex items-start gap-2 text-sm text-good">
          <Check className="mt-0.5 size-4 shrink-0" />
          <span>
            „{result.headline}“ —{" "}
            {t("llmBackends.testOk", { model: result.model, ms: number(result.ms) })}
          </span>
        </p>
      )}
      {result?.ok === false && (
        <p className="flex items-start gap-2 break-all text-sm text-bad">
          <X className="mt-0.5 size-4 shrink-0" />
          <span>{result.problem}</span>
        </p>
      )}
    </li>
  );
}

/** Lets an admin add, change, test and remove the LLM servers players can run on. */
export function LLMBackends() {
  const { t, error: describeError } = useI18n();
  const list = useApi<List>("/api/admin/llm-backends");
  const [editing, setEditing] = useState<Backend | "new" | null>(null);

  function done() {
    setEditing(null);
    void list.reload();
  }

  return (
    <Card title={t("llmBackends.title")} icon={<Server className="size-4" />}>
      <p className="text-sm text-muted">{t("llmBackends.intro")}</p>
      {list.error && <Alert>{describeError(list.error)}</Alert>}
      {list.loading && !list.data && <Loading />}
      {list.data && (
        <>
          {list.data.backends.length === 0 ? (
            <p className="mt-3 text-sm text-muted">{t("llmBackends.empty")}</p>
          ) : (
            <ul className="mt-2 divide-y divide-rule/60">
              {list.data.backends.map((b) => (
                <BackendRow
                  key={b.name}
                  backend={b}
                  onEdit={() => setEditing(b)}
                  onDeleted={done}
                />
              ))}
            </ul>
          )}
          {editing === null ? (
            <div className="mt-3">
              <Button variant="secondary" onClick={() => setEditing("new")}>
                {t("llmBackends.add")}
              </Button>
            </div>
          ) : (
            <BackendForm
              key={editing === "new" ? "" : editing.name}
              list={list.data}
              editing={editing === "new" ? null : editing}
              onDone={done}
            />
          )}
        </>
      )}
    </Card>
  );
}
