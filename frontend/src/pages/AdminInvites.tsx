import { type FormEvent, useState } from "react";
import { api } from "../api";
import { Alert, Badge, Button, Card, Field, Input, Loading } from "../components/ui";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";

type Invite = {
  note: string;
  grants_admin: boolean;
  created_at: number;
  expires_at: number;
  used_at: number | null;
  used_by: string | null;
};

type InviteList = { invites: Invite[]; now: number };

export function AdminInvites() {
  const { t, dateTime, error: describe } = useI18n();
  const list = useApi<InviteList>("/api/admin/invites");
  const [note, setNote] = useState("");
  const [link, setLink] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const { busy, error, run } = useAction();

  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await run(() => api.post<{ link: string }>("/api/admin/invites", { note }));
    if (result) {
      setLink(result.link);
      setCopied(false);
      setNote("");
      void list.reload();
    }
  }

  async function copy() {
    if (!link) return;
    await navigator.clipboard.writeText(link);
    setCopied(true);
  }

  return (
    <>
      <h1 className="text-2xl font-bold sm:text-3xl">{t("invites.title")}</h1>
      <Card>
        <form onSubmit={submit} className="flex flex-col gap-3 sm:flex-row sm:items-end">
          <div className="flex-1">
            <Field label={t("invites.note")}>
              <Input
                value={note}
                onChange={(e) => setNote(e.target.value)}
                maxLength={100}
                placeholder={t("invites.notePlaceholder")}
              />
            </Field>
          </div>
          <Button type="submit" busy={busy}>
            {t("invites.create")}
          </Button>
        </form>
        {error && (
          <div className="mt-3">
            <Alert>{describe(error)}</Alert>
          </div>
        )}
        {link && (
          <div className="mt-4 space-y-2 rounded-lg border border-good/40 bg-good/10 p-3">
            <p className="text-sm font-medium text-good">{t("invites.created")}</p>
            <div className="flex gap-2">
              <Input
                readOnly
                value={link}
                onFocus={(e) => e.target.select()}
                className="font-mono text-sm"
              />
              <Button variant="secondary" onClick={copy}>
                {copied ? t("invites.copied") : t("invites.copy")}
              </Button>
            </div>
          </div>
        )}
      </Card>

      <Card title={t("invites.recent")}>
        {list.loading && <Loading />}
        {list.error && <Alert>{describe(list.error)}</Alert>}
        {list.data && list.data.invites.length === 0 && (
          <p className="text-muted">{t("invites.empty")}</p>
        )}
        {list.data && list.data.invites.length > 0 && (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="text-xs uppercase tracking-wide text-muted">
                <tr className="border-b border-rule">
                  <th className="py-2 pr-4 font-medium">{t("invites.colNote")}</th>
                  <th className="py-2 pr-4 font-medium">{t("invites.colCreated")}</th>
                  <th className="py-2 font-medium">{t("invites.colStatus")}</th>
                </tr>
              </thead>
              <tbody>
                {list.data.invites.map((invite) => (
                  <tr
                    key={`${invite.created_at}-${invite.note}-${invite.expires_at}`}
                    className="border-b border-rule/60 last:border-0"
                  >
                    <td className="py-2 pr-4">
                      {invite.note || "–"}{" "}
                      {invite.grants_admin && <Badge tone="accent">{t("invites.admin")}</Badge>}
                    </td>
                    <td className="py-2 pr-4 text-muted">{dateTime(invite.created_at)}</td>
                    <td className="py-2">
                      {invite.used_by ? (
                        <Badge tone="good">{t("invites.usedBy", { login: invite.used_by })}</Badge>
                      ) : invite.expires_at <= (list.data?.now ?? 0) ? (
                        <Badge>{t("invites.expired")}</Badge>
                      ) : (
                        <Badge tone="warn">
                          {t("invites.open", { date: dateTime(invite.expires_at) })}
                        </Badge>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </>
  );
}
