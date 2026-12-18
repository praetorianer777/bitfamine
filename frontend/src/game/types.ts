export type RoundStatus = "open" | "running" | "paused" | "finished";

export type RoundSummary = {
  id: number;
  name: string;
  tick_minutes: number;
  total_ticks: number;
  status: RoundStatus;
  current_tick: number;
  started_at: number | null;
  created_at: number;
  ticks_per_day: number;
  players: number;
  max_players: number;
  company_id: number;
  speed: number;
};

export type Building = {
  id: number;
  kind: string;
  level: number;
  /** Seconds of round time, like RoundView.round_time. */
  ready_at: number;
  started_at?: number;
  constructing?: boolean;
  progress: number;
  setting?: string;
  idle_reason?: string;
  ready: boolean;
  seconds_left: number;
  producer: boolean;
  upgrade_cost: number | null;
  allowed_grades: string[];
  output_per_day: number;
  chips_per_day: number;
  build_seconds: number;
  /** What cancelling the running construction pays back. */
  refund: number | null;
};

export type QueuedConstruction = {
  id: number;
  kind: string;
  building_id?: number;
  grade?: string;
  waiting?: string;
  level: number;
  cost: number;
  build_seconds: number;
};

export type BuildOption = {
  kind: string;
  cost: number;
  build_minutes: number;
  build_seconds: number;
  power_kw: number;
  engineers: number;
  output_per_day: number;
  capacity: number;
};

export type MarketRow = {
  item: string;
  reference: number;
  bid: number;
  ask: number;
  last: number | null;
  stock: number;
};

export type Order = {
  id: number;
  company_id: number;
  item: string;
  side: "buy" | "sell";
  price: number;
  amount: number;
  placed_tick: number;
  expires_at: number;
};

export type Params = Record<string, string | number>;

export type QueuedAction = {
  id: number;
  kind: string;
  params: Params;
  submitted_at: number;
};

export type GameEvent = {
  id: number;
  tick: number;
  kind: string;
  company_id: number | null;
  payload: Record<string, string | number | boolean | null>;
  public: boolean;
};

export type CompanyRef = {
  id: number;
  name: string;
  archetype: string;
  bot?: boolean;
  npc?: boolean;
  llm?: boolean;
};

export type RoundView = {
  round: RoundSummary;
  now: number;
  round_time: number;
  next_tick_at: number | null;
  day: number;
  company: CompanyRef & {
    capital: number;
    engineers: number;
    reputation: number;
    inventory: Record<string, number>;
  };
  load: {
    power_needed: number;
    power: number;
    engineers_needed: number;
    office: number;
    stored: number;
    storage: number;
  };
  buildings: Building[];
  build_queue: QueuedConstruction[];
  build_options: BuildOption[];
  market: MarketRow[];
  orders: Order[];
  queued: QueuedAction[];
  events: GameEvent[];
  news: GameEvent[];
  companies: CompanyRef[];
  production: {
    wafers: number;
    wafer_capacity: number;
    tested: number;
    tested_capacity: number;
    chips: Record<string, number>;
  };
  since: {
    from_tick: number;
    capital: number;
    inventory: Record<string, number>;
    events: Record<string, number>;
  } | null;
  rules: {
    hire_cost: number;
    max_queue: number;
    refund_percent: number;
    speed: number;
    salary_per_day: number;
    max_constructions: number;
    max_building_level: number;
    order_lifetime_days: number;
    trade_fee_bps: number;
    min_test_lab_level: Record<string, number>;
    chips_per_wafer: Record<string, number>;
    grades: string[];
    items: string[];
  };
};
