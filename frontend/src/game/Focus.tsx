import { Compass } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import type { Params, RoundView } from "./types";
import { useWhen } from "./when";

type Act = (kind: string, params: Params) => Promise<boolean>;

/** What the company specialises in: one choice for good, from mid-round on. */
export function Focus({ view, act }: { view: RoundView; act: Act }) {
  const { t, label, number } = useI18n();
  const when = useWhen(view);
  const [picked, setPicked] = useState("");
  const { focus } = view;
  const effect = (o: string) =>
    label(
      `focus.effects.${o}`,
      "",
      Object.fromEntries(Object.entries(focus.numbers[o] ?? {}).map(([k, n]) => [k, number(n)])),
    );
  const name = (o: string) => label(`focus.names.${o}`, o);
  return (
    <Card title={t("focus.title")} icon={<Compass className="size-4" />}>
      {focus.chosen ? (
        <div className="space-y-2 text-sm">
          <Badge tone="good">{name(focus.chosen)}</Badge>
          <p className="text-xs text-muted">{effect(focus.chosen)}</p>
        </div>
      ) : (
        <>
          <p className="text-xs text-muted">
            {t("focus.hint")}{" "}
            {!focus.open &&
              focus.opens_tick > 0 &&
              t("focus.opens", { when: when(focus.opens_tick) })}
          </p>
          <ul className="mt-3 divide-y divide-rule text-sm">
            {focus.options.map((o) => (
              <li key={o} className="space-y-2 py-3">
                <span className="font-semibold">{name(o)}</span>
                <p className="text-xs text-muted">{effect(o)}</p>
                {focus.open &&
                  (picked === o ? (
                    <div className="flex flex-wrap items-center gap-2">
                      <Button size="sm" onClick={() => act("choose_focus", { focus: o })}>
                        {t("focus.confirm", { name: name(o) })}
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => setPicked("")}>
                        {t("focus.back")}
                      </Button>
                    </div>
                  ) : (
                    <Button size="sm" variant="secondary" onClick={() => setPicked(o)}>
                      {t("focus.choose")}
                    </Button>
                  ))}
              </li>
            ))}
          </ul>
        </>
      )}
    </Card>
  );
}
