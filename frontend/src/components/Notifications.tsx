import { Bell } from "lucide-react";
import { useState } from "react";
import { api } from "../api";
import { useAction, useApi } from "../hooks";
import { useI18n } from "../i18n";
import { useSession } from "../session";
import { Alert, Button, Card } from "./ui";

type Settings = { available: boolean; server: string; topic: string };

/** Turns push notifications through the server's ntfy server on and off. */
export function Notifications() {
  const { t, locale, error: describeError } = useI18n();
  const { account } = useSession();
  const settings = useApi<Settings>("/api/me/notifications");
  const { busy, error, run } = useAction();
  const [sent, setSent] = useState(false);
  const s = settings.data;
  if (!s || (!s.available && !account?.is_admin)) return null;

  async function change(call: () => Promise<unknown>) {
    setSent(false);
    if (await run(call)) await settings.reload();
  }

  return (
    <Card title={t("notify.title")} icon={<Bell className="size-4" />}>
      <div className="space-y-3 text-sm">
        {!s.available ? (
          <p className="text-muted">{t("notify.unavailable")}</p>
        ) : !s.topic ? (
          <>
            <p className="text-muted">{t("notify.intro")}</p>
            <Button
              size="sm"
              busy={busy}
              onClick={() => change(() => api.put("/api/me/notifications", { locale }))}
            >
              {t("notify.on")}
            </Button>
          </>
        ) : (
          <>
            <ol className="list-decimal space-y-1 pl-5 text-muted">
              <li>{t("notify.stepApp")}</li>
              <li>{t("notify.stepServer", { server: s.server })}</li>
              <li>
                {t("notify.stepTopic")}
                <code className="mt-1 block select-all break-all rounded border border-rule bg-paper/70 px-2 py-1 font-mono text-xs text-ink">
                  {s.topic}
                </code>
              </li>
            </ol>
            <p className="text-xs text-muted">{t("notify.secret")}</p>
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                busy={busy}
                onClick={async () => {
                  setSent(false);
                  if (await run(() => api.post("/api/me/notifications/test"))) setSent(true);
                }}
              >
                {t("notify.test")}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                busy={busy}
                onClick={() => change(() => api.delete("/api/me/notifications"))}
              >
                {t("notify.off")}
              </Button>
            </div>
            {sent && <p className="text-good">{t("notify.sent")}</p>}
          </>
        )}
        {error && <Alert>{describeError(error)}</Alert>}
      </div>
    </Card>
  );
}
