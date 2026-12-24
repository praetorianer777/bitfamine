import { useI18n } from "../i18n";
import type { Building, GameEvent, Params } from "./types";

/**
 * Turns engine codes (items, reasons, events, queued actions) into player text.
 * Given the company's buildings, it names them "Fab 2" instead of by their id.
 */
export function useDescribe(buildings: Building[] = []) {
  const { t, label, credits, number } = useI18n();

  const item = (key: unknown) => label(`game.items.${key}`, String(key));
  const building = (key: unknown) => label(`game.buildings.${key}`, String(key));
  const grade = (key: unknown) => label(`game.grades.${key}`, String(key));
  const side = (key: unknown) => label(`game.sides.${key}`, String(key));
  const idle = (key: unknown) => label(`game.idle.${key}`, String(key));
  const archetype = (key: unknown) => label(`game.archetypes.${key}`, String(key));

  const reason = (code: string) => {
    if (code.startsWith("invalid_")) {
      return t("game.reasons.invalid", { field: code.slice("invalid_".length).replace("_", " ") });
    }
    return label(`game.reasons.${code}`, code.replaceAll("_", " "));
  };

  const ordinals = new Map<number, number>();
  const seen = new Map<string, number>();
  for (const b of [...buildings].sort((a, z) => a.id - z.id)) {
    const n = (seen.get(b.kind) ?? 0) + 1;
    seen.set(b.kind, n);
    ordinals.set(b.id, n);
  }
  const buildingName = (id: unknown, kind?: unknown) => {
    const b = buildings.find((x) => x.id === Number(id));
    const n = ordinals.get(Number(id));
    const name = building(b?.kind ?? kind ?? "building");
    return n === undefined ? name : `${name} ${n}`;
  };

  const num = (value: unknown) => (typeof value === "number" ? number(value) : String(value ?? ""));
  const money = (value: unknown) => (typeof value === "number" ? credits(value) : "–");

  function action(kind: string, p: Params): string {
    switch (kind) {
      case "build":
        if (p.kind === "test_lab" && p.grade) {
          return t("game.actions.buildLab", { kind: building(p.kind), grade: grade(p.grade) });
        }
        if (p.kind === "assembly_line" && p.product) {
          return t("game.actions.buildLab", {
            kind: building(p.kind),
            grade: item(`module:${p.product}`),
          });
        }
        return t("game.actions.build", { kind: building(p.kind) });
      case "upgrade":
        return t("game.actions.upgrade", { building: buildingName(p.building_id) });
      case "cancel_construction":
        return t("game.actions.cancel_construction", { building: buildingName(p.building_id) });
      case "cancel_queued":
        return t("game.actions.cancel_queued");
      case "hire":
      case "fire":
        return t(`game.actions.${kind}`, { count: Number(p.count) });
      case "configure":
        return t("game.actions.configure", {
          building: buildingName(p.building_id),
          grade: p.product ? item(`module:${p.product}`) : grade(p.grade),
        });
      case "place_order":
        if (p.standing) return t("game.actions.standing_order", { item: item(p.item) });
        return t("game.actions.place_order", {
          side: side(p.side),
          amount: num(Number(p.amount)),
          item: item(p.item),
          price: money(Number(p.price)),
        });
      case "cancel_order":
        return t("game.actions.cancel_order", { order_id: num(p.order_id) });
      case "press_release":
        return t("game.actions.press_release", { item: item(p.item) });
      case "check_rumor":
        return t("game.actions.check_rumor");
      case "poach":
        return t("game.actions.poach", { count: num(p.count) });
      case "spy":
        return t("game.actions.spy", {
          mission: label(`spy.missions.${p.mission}`, String(p.mission)),
        });
      case "research":
        return t("game.actions.research", {
          track: label(`research.tracks.${p.track}.name`, String(p.track)),
        });
      case "cancel_research":
        return t("game.actions.cancel_research");
      case "megaproject":
        return t("game.actions.megaproject");
      case "cancel_install":
        return t("game.actions.cancel_install");
      case "cancel_hiring":
        return t("game.actions.cancel_hiring");
      case "cancel_megaproject":
        return t("game.actions.cancel_megaproject");
      case "limit_output":
        return t("game.actions.limit_output", {
          building: buildingName(p.building_id),
          percent: num(p.percent),
        });
      case "pause":
      case "resume":
        return t(`game.actions.${kind}`, { building: buildingName(p.building_id) });
      case "campaign":
        return t("game.actions.campaign", { item: item(p.item) });
      case "raise_security":
        return t("game.actions.raise_security");
      case "sue":
        return t("game.actions.sue", { kind: label(`court.kinds.${p.kind}`, String(p.kind)) });
      case "suit_statement":
        return t("game.actions.suit_statement");
      case "answer_interview":
        return t("game.actions.answer_interview");
      case "test_gray":
        return t("game.actions.test_gray");
      case "found_consortium":
      case "invite_consortium":
      case "join_consortium":
      case "leave_consortium":
      case "betray_consortium":
        return t(`game.actions.${kind}`);
      case "deposit_consortium":
      case "withdraw_consortium":
        return t(`game.actions.${kind}`, { amount: money(p.amount) });
      case "buy_shares":
        return t("game.actions.buy_shares", { shares: num(p.shares) });
      case "buy_back":
        return t("game.actions.buy_back", { shares: num(p.shares) });
      case "bid_tender":
        return t("game.actions.bid_tender", { price: money(p.price) });
      case "choose_focus":
        return t("game.actions.choose_focus", {
          focus: label(`focus.names.${p.focus}`, String(p.focus)),
        });
      case "withdraw_bid":
        return t("game.actions.withdraw_bid");
      case "buy_gray":
        return t("game.actions.buy_gray", { units: num(p.units) });
      case "plant_rumor":
        return t("game.actions.plant_rumor");
      case "take_loan":
        return t("game.actions.take_loan", {
          amount: money(Number(p.amount)),
          days: num(Number(p.days)),
        });
      case "repay_loan":
        return t("game.actions.repay_loan", { loan_id: num(p.loan_id) });
      case "upgrade_node":
        return t("game.actions.upgrade_node", { building: buildingName(p.building_id) });
      case "install":
        return t("game.actions.install", {
          amount: num(Number(p.amount)),
          item: item(p.item),
          building: buildingName(p.building_id),
        });
      case "offer_contract":
        return t("game.actions.offer_contract", {
          side: side(p.side),
          units: num(Number(p.units_per_day)),
          item: item(p.item),
          days: num(Number(p.days)),
          price: money(Number(p.price)),
        });
      case "accept_offer":
      case "reject_offer":
      case "withdraw_offer":
        return t(`game.actions.${kind}`, { offer_id: num(p.offer_id) });
      case "cancel_contract":
        return t("game.actions.cancel_contract", { contract_id: num(p.contract_id) });
    }
    return kind;
  }

  function event(e: GameEvent, names: Map<number, string>): string {
    const p = e.payload;
    switch (e.kind) {
      case "action_rejected":
        return t("game.events.action_rejected", {
          action: label(`game.actionNames.${p.action}`, String(p.action)),
          reason: reason(String(p.reason)),
        });
      case "build_done":
        return t(p.queued ? "game.events.build_queued" : "game.events.build_done", {
          kind: building(p.kind),
        });
      case "construction_started":
        return t("game.events.construction_started", {
          building: buildingName(p.building_id, p.kind),
          level: num(p.level),
        });
      case "construction_waiting":
      case "construction_dropped":
        return t(`game.events.${e.kind}`, {
          building: p.building_id ? buildingName(p.building_id, p.kind) : building(p.kind),
          reason: reason(String(p.reason)),
        });
      case "cancel_construction_done":
        return t("game.events.cancel_construction_done", {
          building: buildingName(p.building_id, p.kind),
          refund: money(p.refund),
        });
      case "cancel_queued_done":
        return t("game.events.cancel_queued_done", {
          building: p.building_id ? buildingName(p.building_id, p.kind) : building(p.kind),
        });
      case "building_completed":
      case "building_idle":
      case "building_running":
        return t(`game.events.${e.kind}`, {
          building: buildingName(p.building_id, p.kind),
          level: num(p.level),
          reason: idle(p.reason),
        });
      case "upgrade_done":
        return p.queued
          ? t("game.events.upgrade_queued", { building: buildingName(p.building_id, p.kind) })
          : t("game.events.upgrade_done", {
              building: buildingName(p.building_id),
              level: num(p.level),
            });
      case "hire_done":
        return t(p.waiting ? "game.events.hire_waiting" : "game.events.hire_done", {
          count: num(p.count),
          engineers: num(p.engineers),
          waiting: num(p.waiting),
        });
      case "engineers_hired":
        return t("game.events.hire_done", { count: num(p.count), engineers: num(p.engineers) });
      case "cancel_hiring_done":
        return t("game.events.cancel_hiring_done", { count: num(p.count) });
      case "building_slowed":
        return t("game.events.building_slowed", {
          building: buildingName(p.building_id, p.kind),
          percent: num(p.percent),
          reason: idle(p.reason),
        });
      case "fire_done":
        return t(`game.events.${e.kind}`, { count: num(p.count), engineers: num(p.engineers) });
      case "configure_done":
        return t(p.later ? "game.events.configure_later" : "game.events.configure_done", {
          building: buildingName(p.building_id, p.product ? "assembly_line" : "test_lab"),
          grade: p.product ? item(`module:${p.product}`) : grade(p.grade),
        });
      case "payroll":
        return t("game.events.payroll", { amount: money(p.amount) });
      case "running_costs":
        return t("game.events.running_costs", {
          amount: money(p.amount),
          power: money(p.power),
          maintenance: money(p.maintenance),
          storage: money(p.storage),
        });
      case "overdrawn":
        return t("game.events.overdrawn", { capital: money(p.capital) });
      case "place_order_done":
        if (p.standing) return t("game.events.standing_order_done", { item: item(p.item) });
        return t(p.waiting ? "game.events.place_order_waiting" : "game.events.place_order_done", {
          waiting: num(p.waiting),
          reason: reason(String(p.waiting_for ?? "")),
          order_id: num(p.order_id),
          side: side(p.side),
          amount: num(p.amount),
          item: item(p.item),
          price: money(p.price),
        });
      case "cancel_order_done":
        return t("game.events.cancel_order_done", { order_id: num(p.order_id) });
      case "order_expired":
        return t("game.events.order_expired", { order_id: num(p.order_id), amount: num(p.amount) });
      case "order_filled": {
        const other =
          typeof p.counterparty === "number"
            ? (names.get(p.counterparty) ?? `#${p.counterparty}`)
            : t("game.events.worldMarket");
        const vars = {
          amount: num(p.amount),
          item: item(p.item),
          other,
          price: money(p.price),
          fee: money(p.fee),
        };
        if (p.side === "buy") return t("game.events.bought", vars);
        const sold = t("game.events.sold", vars);
        return p.bonus
          ? `${sold} ${t("game.events.world_bonus", { bonus: money(p.bonus) })}`
          : sold;
      }
      case "offer_contract_done":
        if (p.manipulation) {
          return `${t("game.events.offer_contract_done", { offer_id: num(p.offer_id) })} ${t(
            "game.events.manipulation_flagged",
            { distrust: num(p.distrust) },
          )}`;
        }
        return t("game.events.offer_contract_done", { offer_id: num(p.offer_id) });
      case "offer_received":
      case "offer_accepted":
      case "offer_rejected":
      case "offer_withdrawn":
      case "offer_expired":
      case "accept_offer_done":
      case "reject_offer_done":
      case "withdraw_offer_done":
        return t(`game.events.${e.kind}`, {
          offer_id: num(p.offer_id),
          contract_id: num(p.contract_id),
          from: typeof p.from === "number" ? (names.get(p.from) ?? `#${p.from}`) : "",
          prepayment: money(p.prepayment),
        });
      case "contract_delivery": {
        const text = t(
          p.refused ? "game.events.contract_refused" : "game.events.contract_delivery",
          {
            contract_id: num(p.contract_id),
            units: num(p.units),
            due: num(p.due),
            item: item(p.item),
            paid: money(p.paid),
            penalty: money(p.penalty),
            delivery: num(p.delivery),
            of: num(p.of),
            refused: num(p.refused),
          },
        );
        return p.bonus
          ? `${text} ${t("game.events.trade_bonus", { bonus: money(p.bonus) })}`
          : text;
      }
      case "contract_broken":
      case "contract_fulfilled":
        return t(
          p.reputation === 0
            ? "game.events.contract_fulfilled_no_reputation"
            : "game.events.contract_fulfilled",
          { contract_id: num(p.contract_id), delivered: num(p.delivered) },
        );
      case "contract_cancelled":
      case "cancel_contract_done":
        return t(`game.events.${e.kind}`, {
          contract_id: num(p.contract_id),
          exit_fee: money(p.exit_fee),
          refund: money(p.refund),
          delivered: num(p.delivered),
        });
      case "spy_done": {
        const parts: string[] = [];
        if (!p.success) parts.push(t("game.events.spy_failed", { target: String(p.target ?? "") }));
        const r = (p.report ?? {}) as Record<string, unknown>;
        if (p.success && r.stock) {
          const stock = Object.entries(r.stock as Record<string, number>)
            .map(([k, n]) => `${number(n)} ${item(k)}`)
            .join(", ");
          parts.push(
            t("game.events.spy_stock", { target: String(p.target ?? ""), stock: stock || "–" }),
          );
        }
        if (p.success && "capital" in r) {
          const sites = ((r.building as string[] | null) ?? []).map(building).join(", ");
          parts.push(
            t("game.events.spy_plans", {
              target: String(p.target ?? ""),
              capital: money(r.capital),
              building: sites || "–",
            }),
          );
          for (const b of (r.bids as { item: string; price: number }[] | null) ?? []) {
            parts.push(t("game.events.spy_bid", { item: item(b.item), price: money(b.price) }));
          }
        }
        if (p.success && r.track) {
          parts.push(
            t("game.events.spy_research", {
              target: String(p.target ?? ""),
              track: label(`research.tracks.${r.track}.name`, String(r.track)),
              level: num(r.level),
            }),
          );
        }
        if (p.success && "contracts" in r) {
          const list = ((r.contracts as Record<string, unknown>[] | null) ?? [])
            .map((k) =>
              t(k.side === "sell" ? "game.events.spy_sells" : "game.events.spy_buys", {
                units: num(k.units),
                item: item(k.item),
                days: num(k.days),
                price: money(k.price),
                partner: String(k.partner ?? ""),
              }),
            )
            .join("; ");
          parts.push(
            t("game.events.spy_contracts", { target: String(p.target ?? ""), list: list || "–" }),
          );
        }
        if (p.caught) parts.push(t("game.events.spy_was_caught"));
        return parts.join(" ");
      }
      case "dumping_noted":
        return t("game.events.dumping_noted", {
          items: ((p.items as string[] | null) ?? []).map(item).join(", "),
        });
      case "antitrust_fine":
        return t("game.events.antitrust_fine", { fine: money(p.fine) });
      case "sue_done":
        return t("game.events.sue_done", {
          defendant: String(p.defendant ?? ""),
          evidence: num(p.evidence),
          cost: money(p.cost),
        });
      case "sued":
        return t("game.events.sued", {
          plaintiff: String(p.plaintiff ?? ""),
          kind: label(`court.kinds.${p.kind}`, String(p.kind)),
        });
      case "suit_statement_done":
        return t("game.events.suit_statement_done");
      case "interview_requested":
        return t("game.events.interview_requested", {
          topic: label(`interview.topics.${p.topic}`, String(p.topic)),
        });
      case "test_gray_done":
        return t("game.events.test_gray_done", {
          item: item(p.item),
          quality: label(`gray.quality.${p.quality}`, String(p.quality), {
            bad: num(Math.round(Number(p.bad_bps ?? 0) / 100)),
          }),
          cost: money(p.cost),
        });
      case "buy_gray_done":
        return t("game.events.buy_gray_done", {
          units: num(p.units),
          item: item(p.item),
          cost: money(p.cost),
        });
      case "found_consortium_done":
      case "join_consortium_done":
        return t(`game.events.${e.kind}`, { consortium: String(p.name ?? p.consortium ?? "") });
      case "invite_consortium_done":
        return t("game.events.invite_consortium_done", {
          name: typeof p.company_id === "number" ? (names.get(p.company_id) ?? "") : "",
        });
      case "consortium_invited":
        return t("game.events.consortium_invited", {
          from: String(p.from ?? ""),
          consortium: String(p.consortium ?? ""),
        });
      case "deposit_consortium_done":
      case "withdraw_consortium_done":
      case "leave_consortium_done":
      case "betray_consortium_done":
        return t(`game.events.${e.kind}`, { amount: money(p.amount), treasury: money(p.treasury) });
      case "consortium_cover":
        return t("game.events.consortium_cover", {
          for: String(p.for ?? ""),
          units: num(p.units),
          item: item(p.item),
          paid: money(p.paid),
        });
      case "consortium_bailout":
        return t("game.events.consortium_bailout", { amount: money(p.amount) });
      case "buy_shares_done":
        return t(
          p.takeover
            ? "game.events.takeover_done"
            : p.notice
              ? "game.events.takeover_notice_done"
              : "game.events.buy_shares_done",
          {
            days: num(p.days),
            shares: num(p.shares),
            target: String(p.target ?? ""),
            held: num(p.held),
            cost: money(p.cost),
          },
        );
      case "shares_bought_by":
        return t(
          p.takeover
            ? "game.events.taken_over"
            : p.notice
              ? "game.events.takeover_notice_by"
              : "game.events.shares_bought_by",
          {
            days: num(p.days),
            buyer: String(p.buyer ?? ""),
            shares: num(p.shares),
            held: num(p.held),
            cost: money(p.cost),
          },
        );
      case "buy_back_done":
        return t(p.independent ? "game.events.independent" : "game.events.buy_back_done", {
          shares: num(p.shares),
          cost: money(p.cost),
        });
      case "shares_bought_back":
        return t("game.events.shares_bought_back", { shares: num(p.shares), cost: money(p.cost) });
      case "dividend_paid":
        return t("game.events.dividend_paid", {
          parent: String(p.parent ?? ""),
          amount: money(p.amount),
        });
      case "broker_share":
        return t("game.events.broker_share", { amount: money(p.amount) });
      case "dividend_received":
        return t("game.events.dividend_received", {
          subsidiary: String(p.subsidiary ?? ""),
          amount: money(p.amount),
        });
      case "choose_focus_done":
        return t("game.events.choose_focus_done", {
          focus: label(`focus.names.${p.focus}`, String(p.focus)),
        });
      case "tender_lost":
        return t(p.busy ? "game.events.tender_busy" : "game.events.tender_lost", {
          item: item(p.item),
          price: money(p.price),
          name: String(p.name ?? ""),
        });
      case "bid_tender_done":
      case "withdraw_bid_done":
      case "tender_won":
      case "tender_delivered":
      case "tender_failed":
        return t(`game.events.${e.kind}`, {
          item: item(p.item),
          units: num(p.units),
          delivered: num(p.delivered ?? 0),
          price: money(p.price ?? 0),
          deposit: money(p.deposit ?? 0),
          name: String(p.name ?? ""),
        });
      case "gray_defects":
        return t("game.events.gray_defects", {
          units: num(p.units),
          of: num(p.of),
          item: item(p.item),
        });
      case "answer_interview_done":
        return t("game.events.answer_interview_done");
      case "spy_caught":
        return t("game.events.spy_caught", { spy: String(p.spy ?? "") });
      case "cancel_research_done":
        return t("game.events.cancel_research_done", {
          track: label(`research.tracks.${p.track}.name`, String(p.track)),
        });
      case "research_done":
      case "research_started":
        return t(p.waiting ? "game.events.research_waiting" : "game.events.research_done", {
          track: label(`research.tracks.${p.track}.name`, String(p.track)),
          level: num(p.level),
          cost: money(p.cost),
        });
      case "research_completed":
        return t("game.events.research_completed", {
          track: label(`research.tracks.${p.track}.name`, String(p.track)),
          level: num(p.level),
        });
      case "rumor_hurts":
        return t("game.events.rumor_hurts", { damage: num(p.damage) });
      case "megaproject_done":
      case "megaproject_started":
        if (p.paid !== undefined) {
          return t(p.pledged ? "game.events.megaproject_pledged" : "game.events.megaproject_paid", {
            stage: num(p.stage),
            paid: money(p.paid),
            pledged: money(p.pledged ?? 0),
          });
        }
        return t(p.waiting ? "game.events.megaproject_waiting" : "game.events.megaproject_done", {
          stage: num(p.stage),
          cost: money(p.cost),
        });
      case "cancel_megaproject_done":
      case "megaproject_dropped":
        return t(`game.events.${e.kind}`, { stage: num(p.stage) });
      case "megaproject_completed":
        return t("game.events.megaproject_completed", { stage: num(p.stage) });
      case "limit_output_done":
        return t("game.events.limit_output_done", {
          building: buildingName(p.building_id),
          percent: num(p.percent),
        });
      case "pause_done":
      case "resume_done":
        return t(`game.events.${e.kind}`, { building: buildingName(p.building_id) });
      case "campaign_done":
        return t("game.events.campaign_done", {
          item: item(p.item),
          units: num(p.units),
          days: num(p.days),
          cost: money(p.cost),
        });
      case "raise_security_done":
        return t("game.events.raise_security_done", { level: num(p.level), cost: money(p.cost) });
      case "poach_done":
        return t(p.success ? "game.events.poach_success" : "game.events.poach_failure", {
          count: num(p.count),
          target: String(p.target ?? ""),
          bonus: money(p.bonus),
        });
      case "poached":
        return t("game.events.poached", { count: num(p.count), poacher: String(p.poacher ?? "") });
      case "poach_failed":
        return t("game.events.poach_failed", { poacher: String(p.poacher ?? "") });
      case "check_rumor_done":
        return (
          t(p.true ? "game.events.check_rumor_true" : "game.events.check_rumor_false", {
            planter: String(p.planter ?? ""),
          }) +
          (p.planter
            ? ` ${t("game.events.check_rumor_traced", { planter: String(p.planter) })}`
            : "")
        );
      case "plant_rumor_done":
        return `${t("game.events.plant_rumor_done", { cost: money(p.cost) })}${
          p.damage ? ` ${t("game.events.plant_rumor_hit", { damage: num(p.damage) })}` : ""
        }`;
      case "rumor_traced":
        return t("game.events.rumor_traced");
      case "take_loan_done":
        return t("game.events.take_loan_done", { amount: money(p.amount), days: num(p.days) });
      case "repay_loan_done":
        return t("game.events.repay_loan_done", { amount: money(p.amount), left: money(p.left) });
      case "loan_due":
        return t("game.events.loan_due", { amount: money(p.amount) });
      case "liquidated":
        return t("game.events.liquidated", { capital: money(p.capital) });
      case "upgrade_node_done":
        return t("game.events.upgrade_node_done", {
          building: buildingName(p.building_id),
          cost: money(p.cost),
        });
      case "install_done":
        return t(p.waiting ? "game.events.install_waiting" : "game.events.install_done", {
          amount: num(p.amount),
          waiting: num(p.waiting),
          item: item(p.item),
          building: buildingName(p.building_id),
        });
      case "modules_installed":
        return t("game.events.install_done", {
          amount: num(p.amount),
          item: item(p.item),
          building: buildingName(p.building_id),
        });
      case "cancel_install_done":
        return t("game.events.cancel_install_done", { building: buildingName(p.building_id) });
      case "compute_sold":
        return t(p.lost ? "game.events.compute_lost" : "game.events.compute_sold", {
          units: num(p.units),
          lost: num(p.lost),
          price: money(p.price),
        });
      case "modules_worn":
        return t("game.events.modules_worn", {
          building: buildingName(p.building_id),
          worn: Object.entries((p.worn ?? {}) as Record<string, number>)
            .map(([i, n]) => `${num(n)} ${item(i)}`)
            .join(", "),
        });
      case "trade":
        return t("game.events.trade", {
          amount: num(p.amount),
          item: item(p.item),
          price: money(p.price),
        });
    }
    return e.kind;
  }

  return { action, event, item, building, buildingName, grade, side, idle, archetype, reason };
}

/** Parses a price typed by a player ("12.50" or "12,50") into cents. */
export function parseCredits(text: string): number | null {
  const match = /^\s*(\d{1,9})(?:[.,](\d{1,2}))?\s*$/.exec(text);
  if (!match) return null;
  const [, whole = "0", fraction = ""] = match;
  return Number(whole) * 100 + Number(fraction.padEnd(2, "0"));
}

/** Formats a countdown to the second: "1:02:05" or "12:05". */
export function formatCountdown(seconds: number): string {
  const s = Math.max(0, Math.ceil(seconds));
  const two = (n: number) => String(n).padStart(2, "0");
  const hours = Math.floor(s / 3600);
  const rest = `${two(Math.floor((s % 3600) / 60))}:${two(s % 60)}`;
  return hours > 0 ? `${hours}:${rest}` : rest;
}

/** Formats a number of seconds as "2 h 05 min", "14 min" or "< 1 min". */
export function formatDuration(seconds: number): string {
  if (seconds < 60) return "< 1 min";
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return `${hours} h ${String(minutes % 60).padStart(2, "0")} min`;
  return `${Math.floor(hours / 24)} d ${hours % 24} h`;
}
