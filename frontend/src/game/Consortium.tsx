import { Handshake } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card, Select } from "../components/ui";
import { useI18n } from "../i18n";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export function Consortium({ view, act }: { view: RoundView; act: Act }) {
  const { t, credits, number } = useI18n();
  const me = view.company.id;
  const names = new Map(view.companies.map((c) => [c.id, c.name]));
  names.set(me, view.company.name);
  const mine = view.consortiums.find((k) => k.mine);
  const invites = view.consortiums.filter((k) => k.invited);
  const inAny = new Set(view.consortiums.flatMap((k) => k.members));
  const candidates = view.companies.filter((c) => c.id !== me && !c.npc && !inAny.has(c.id));
  const [name, setName] = useState("");
  const [amount, setAmount] = useState(1000);
  const [invitee, setInvitee] = useState(candidates[0]?.id ?? 0);
  const [confirm, setConfirm] = useState(false);
  const cents = amount * 100;
  return (
    <Card
      title={t("consortium.title")}
      icon={<Handshake className="size-4" />}
      collapsible={!mine && invites.length === 0}
    >
      <p className="text-xs text-muted">{t("consortium.hint")}</p>
      {mine ? (
        <div className="mt-2 space-y-3 text-sm">
          <div className="flex flex-wrap items-center gap-2">
            <span className="font-semibold">{mine.name}</span>
            <Badge>{t("consortium.treasury", { amount: credits(mine.treasury ?? 0) })}</Badge>
          </div>
          <ul className="text-xs text-muted">
            {mine.members.map((m) => (
              <li key={m}>
                {t("consortium.member", {
                  name: names.get(m) ?? "?",
                  deposit: credits(mine.deposits?.[m] ?? 0),
                })}
              </li>
            ))}
          </ul>
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="number"
              min={1}
              value={amount}
              onChange={(e) => setAmount(Math.max(1, Number(e.target.value)))}
              aria-label={t("consortium.amount")}
              className="w-28 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
            />
            <Button
              size="sm"
              variant="secondary"
              onClick={() => act("deposit_consortium", { amount: cents })}
            >
              {t("consortium.deposit")}
            </Button>
            <Button
              size="sm"
              variant="ghost"
              onClick={() => act("withdraw_consortium", { amount: cents })}
            >
              {t("consortium.withdraw")}
            </Button>
          </div>
          {candidates.length > 0 && mine.members.length < view.rules.max_members && (
            <div className="flex flex-wrap items-center gap-2">
              <Select
                value={invitee}
                onChange={(e) => setInvitee(Number(e.target.value))}
                aria-label={t("consortium.invitee")}
                className="w-auto py-1 text-sm"
              >
                {candidates.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </Select>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => act("invite_consortium", { company_id: invitee })}
              >
                {t("consortium.invite")}
              </Button>
            </div>
          )}
          <div className="flex flex-wrap gap-2 border-t border-rule pt-2">
            <Button size="sm" variant="ghost" onClick={() => act("leave_consortium", {})}>
              {t("consortium.leave")}
            </Button>
            {mine.members.length > 1 &&
              (confirm ? (
                <Button
                  size="sm"
                  variant="danger"
                  onClick={async () => {
                    await act("betray_consortium", {});
                    setConfirm(false);
                  }}
                >
                  {t("consortium.betrayConfirm", { amount: credits(mine.treasury ?? 0) })}
                </Button>
              ) : (
                <Button size="sm" variant="ghost" onClick={() => setConfirm(true)}>
                  {t("consortium.betray")}
                </Button>
              ))}
          </div>
        </div>
      ) : (
        <div className="mt-2 space-y-3 text-sm">
          {invites.map((k) => (
            <div key={k.id} className="flex flex-wrap items-center justify-between gap-2">
              <span>
                {t("consortium.invitation", {
                  name: k.name,
                  members: k.members.map((m) => names.get(m) ?? "?").join(", "),
                })}
              </span>
              <Button size="sm" onClick={() => act("join_consortium", { consortium_id: k.id })}>
                {t("consortium.join")}
              </Button>
            </div>
          ))}
          <form
            className="flex flex-wrap items-center gap-2"
            onSubmit={async (e) => {
              e.preventDefault();
              if (await act("found_consortium", { name })) setName("");
            }}
          >
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={40}
              placeholder={t("consortium.namePlaceholder")}
              aria-label={t("consortium.name")}
              className="min-w-0 flex-1 rounded-md border border-rule bg-panel px-2 py-1 text-sm"
            />
            <Button size="sm" variant="secondary" type="submit" disabled={name.trim() === ""}>
              {t("consortium.found", { cost: credits(view.rules.consortium_cost) })}
            </Button>
          </form>
          {view.consortiums.length > 0 && (
            <ul className="text-xs text-muted">
              {view.consortiums.map((k) => (
                <li key={k.id}>
                  {t("consortium.other", {
                    name: k.name,
                    members: number(k.members.length),
                  })}
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </Card>
  );
}
