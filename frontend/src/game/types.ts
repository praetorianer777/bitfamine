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
  /** What a lab or line switches to once its construction is done. */
  next_setting?: string;
  idle_reason?: string;
  /** What the building lacks while it runs only in part, and the permille it then makes. */
  short_of?: string;
  share?: number;
  paused?: boolean;
  /** Percent of its output the owner lets it make; unset for all of it. */
  limit?: number;
  ready: boolean;
  seconds_left: number;
  producer: boolean;
  upgrade_cost: number | null;
  allowed_grades: string[];
  allowed_products: string[];
  output_per_day: number;
  chips_per_day: number;
  build_seconds: number;
  /** What cancelling the running construction pays back. */
  refund: number | null;
  /** Modules installed in a data center hall, by item. */
  installed?: Record<string, number>;
  /** Modules that go in once there is stock and a free slot. */
  to_install?: Record<string, number>;
  slots: number;
  compute_per_day: number;
  node?: number;
  down_until?: number;
  /** What moving a fab to the advanced node costs; 0 once it is there. */
  node_cost: number;
};

export type QueuedConstruction = {
  id: number;
  kind: string;
  building_id?: number;
  /** The queue id of the new building this upgrades. */
  after?: number;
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
  off_core: boolean;
};

export type MarketRow = {
  item: string;
  reference: number;
  bid: number;
  ask: number;
  last: number | null;
  stock: number;
  /** What the world buys a day, and what it still takes right now. */
  demand: number;
  wanted: number;
  /** The bid expected in outlook_hours. */
  outlook: number;
  outlook_low: number;
  outlook_high: number;
  /** What contracts take from the stock at the coming midnight. */
  reserved: number;
  /** Quoted price at past midnights, oldest first. */
  history: number[];
};

export type Order = {
  id: number;
  company_id: number;
  item: string;
  side: "buy" | "sell";
  price: number;
  amount: number;
  /** Units that wait for money, room or goods, and why. */
  waiting?: number;
  waiting_for?: string;
  placed_tick: number;
  expires_at: number;
  /** Offers all spare goods at the world's bid, not below floor, until cancelled. */
  standing?: boolean;
  floor?: number;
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
  payload: Record<string, string | number | boolean | null | Record<string, unknown>>;
  public: boolean;
};

export type CompanyRef = {
  id: number;
  name: string;
  archetype: string;
  bot?: boolean;
  npc?: boolean;
  llm?: boolean;
  /** What it specialises in, once it chose. */
  focus?: string;
};

export type Terms = {
  seller: number;
  buyer: number;
  item: string;
  units_per_day: number;
  days: number;
  start_in_days: number;
  price: number;
  prepay_bps: number;
  penalty_per_unit: number;
  breach_after: number;
  exit_fee: number;
};

export type Offer = {
  id: number;
  thread: number;
  round: number;
  from: number;
  to: number;
  terms: Terms;
  message?: string;
  made_tick: number;
  expires_at: number;
  quest?: boolean;
  /** Which party has no contract slot for it, as a refusal code. */
  blocked?: string;
};

export type Contract = {
  id: number;
  terms: Terms;
  signed_tick: number;
  first_tick: number;
  status: "active" | "fulfilled" | "broken" | "cancelled";
  deliveries: number;
  shortfalls: number;
  prepaid: number;
  delivered: number;
  penalties: number;
  end_tick?: number;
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
    loans: { id: number; principal: number; days: number; taken_tick: number; due_tick: number }[];
    debt: number;
    max_loan: number;
    interest_bps: number;
    red_days: number;
    release_day: number;
    morale: number;
    security: number;
    security_cost: number;
  };
  load: {
    power_needed: number;
    power: number;
    engineers_needed: number;
    office: number;
    /** Engineers who wait for a finished office or for money. */
    hiring: number;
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
  rumors: {
    id: number;
    kind: string;
    subject: string;
    item?: string;
    tick: number;
    checked: boolean;
    true?: boolean;
    planter?: string;
    mine: boolean;
  }[];
  consortiums: {
    id: number;
    name: string;
    members: number[];
    mine: boolean;
    invited: boolean;
    treasury?: number;
    deposits?: Record<string, number>;
  }[];
  shares: {
    id: number;
    name: string;
    price: number;
    own: number;
    holders: Record<string, number>;
    /** How many of a holder\'s shares can be bought back now. */
    free: Record<string, number>;
    parent?: number;
    bought_today: number;
    paid?: number;
    notices: Record<string, number>;
    /** When a holder's next locked shares can be bought back. */
    unlocks: Record<string, number>;
    /** What the first 1, 2, 3… shares cost to buy, or to buy back your own. */
    costs: number[];
    /** What those shares of a rival would count in the score at once. */
    counts?: number[];
    /** What your holding counts now. */
    stake?: number;
  }[];
  gray: {
    id: number;
    item: string;
    units: number;
    price: number;
    expires_at: number;
    quality?: string;
    bad_bps?: number;
    /** Units you may still buy: no company gets more than half a lot. */
    available: number;
    test_cost: number;
  }[];
  focus: {
    chosen?: string;
    open: boolean;
    opens_tick: number;
    options: string[];
    numbers: Record<string, Record<string, number>>;
  };
  tenders: {
    id: number;
    item: string;
    units: number;
    max_price: number;
    /** From this price on the order brings all its points, below only its part. */
    reference: number;
    deposit: number;
    bids_until: number;
    due_tick: number;
    open: boolean;
    closed?: boolean;
    bidders: number;
    my_price?: number;
    /** Whether you won it. */
    mine: boolean;
    winner_name?: string;
    price?: number;
    delivered?: number;
    points: number;
    /** What the world pays now. */
    bid: number;
    /** What you would have for it in time if you changed nothing. */
    can_deliver: number;
  }[];
  interview?: {
    id: number;
    topic: string;
    deadline_tick: number;
    questions?: string[];
  };
  lawsuits: {
    id: number;
    kind: string;
    plaintiff: string;
    defendant: string;
    plaintive: boolean;
    evidence: number;
    hearing_tick: number;
    stated: boolean;
    verdict?: string;
    damages: number;
  }[];
  evidence: Record<string, Record<string, number>>;
  advisor: {
    day: number;
    summary: { capital_before: number; capital: number; revenue: number; costs: number };
    hints: {
      kind: string;
      building?: string;
      reason?: string;
      item?: string;
      other?: string;
      count?: number;
      value?: number;
      days?: number;
    }[];
    text?: string;
    wire: boolean;
  } | null;
  /** cost is 0 while a stage is under way or when all are finished. */
  megaproject: {
    stage: number;
    stages: number;
    started_at?: number;
    ready_at?: number;
    cost: number;
    seconds: number;
    points: number;
    partner_percent: number;
    /** Set on the last day: any amount may go into the next stage. */
    finale?: boolean;
    part_cost?: number;
    /** What still goes into the next stage on the last day once it is earned. */
    pledged?: number;
    part_points?: number;
    paid?: number;
    /** The next stage starts once there is money for it. */
    wanted?: boolean;
    /** What the partners buy a day per item, now and with one more stage. */
    partners: Record<string, number>;
    next_partners?: Record<string, number>;
  };
  world_events: {
    id: number;
    kind: string;
    item?: string;
    percent: number;
    start_tick: number;
    end_tick: number;
  }[];
  /** Per item: what a campaign costs, what its customers buy a day, when your own ends. */
  campaigns: { item: string; cost: number; units: number; end_tick?: number; rivals: number[] }[];
  companies: CompanyRef[];
  /** Running totals of the round, by item. */
  progress: {
    sold: Record<string, number>;
    produced: Record<string, number>;
    invested: number;
  };
  research: {
    /** cost and seconds are for the next level, 0 at the top. */
    tracks: { track: string; level: number; cost: number; seconds: number }[];
    project: { track: string; level: number; started_at: number; ready_at: number } | null;
    /** The program that starts once there is money for it. */
    waiting?: string;
  };
  /** The company's score as if the round ended now. */
  standing: {
    rank: number;
    of: number;
    score: number;
    value: number;
    market: number;
    reputation: number;
    company_value: number;
    project: number;
    tender: number;
    max: Record<"value" | "market" | "reputation" | "project" | "tender", number>;
  };
  production: {
    wafers: number;
    wafer_capacity: number;
    tested: number;
    tested_capacity: number;
    chips: Record<string, number>;
    modules: Record<string, number>;
    assembly_capacity: number;
    compute: number;
    compute_today: number;
    compute_bid: number;
    /** The bid expected in outlook_hours, with its range. */
    compute_outlook: number;
    compute_low: number;
    compute_high: number;
    /** What the world buys a day, and what all halls together make. */
    compute_demand: number;
    compute_supply: number;
    /** What you will have to sell at midnight, and how much of it the world will take. */
    compute_offered: number;
    compute_sold: number;
  };
  costs: {
    salaries: number;
    power: number;
    maintenance: number;
    storage: number;
    interest: number;
    total: number;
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
    products: string[];
    recipes: Record<
      string,
      { chip: string; chips: number; part_cost: number; min_level: number; chip_milli: number }
    >;
    items: string[];
    contract_items: string[];
    loan_days: number[];
    loan_step: number;
    press_release_cost: number;
    rumor_check_cost: number;
    max_shares_per_day: number;
    control_shares: number;
    notice_shares: number;
    notice_days: number;
    off_core_percent: number;
    shares_closed: boolean;
    shares_open_tick: number;
    campaign_percent: number;
    tender_failed_reputation: number;
    campaign_days: number;
    outlook_hours: number;
    consortium_cost: number;
    max_members: number;
    rumor_plant_cost: number;
    rumor_kinds: string[];
    poach_bonus: number;
    spy_cost: number;
    spy_missions: string[];
    security_upkeep: number;
    filing_cost: number;
    max_answer: number;
    suit_kinds: string[];
    max_poach: number;
    max_release: number;
    compute_per_module: Record<string, number>;
    hall_modules: string[];
    wear_bps: number;
    contracts: {
      slots: number;
      reputation_value: number;
      max_open_offers: number;
      max_offer_rounds: number;
      max_units_per_day: number;
      max_days: number;
      max_start_in_days: number;
      max_prepay_bps: number;
      max_penalty_multiple: number;
      max_message: number;
    };
  };
  offers: Offer[];
  contracts: Contract[];
};
