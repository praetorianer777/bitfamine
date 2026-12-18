# Bit Famine: Economy Model

This document turns the market of [CONCEPT.md](CONCEPT.md) §4 into an economy that carries a five-week round. It replaces the world market of M1 where the two differ. Numbers are starting values to be tuned in simulation (`bitfamine simulate`) before playtests.

## 1. What is wrong today

Playtests and simulations of M1/M2 showed five problems:

1. **Prices have no anchor.** The world market moves its price 2 % for every tenth of its daily volume that players sell, and only +1 % a day brings it back. Once every company produces, prices fall without a floor: HBM went from 25 to under 8 credits in 35 days, and commodity DRAM to 0.76.
2. **Nobody consumes.** The only buyers are the world market and four NPC corporations. Chips leave the game only by being sold to the world, so the more players produce, the less anything is worth.
3. **Archetypes are labels.** All four start with the same buildings and the same 10,000 credits, and every company can build everything. A Data Center has no data center, and its bonus ("long-term demand contracts") does not exist. In practice every archetype builds fabs and test labs.
4. **Nothing pushes back.** Buildings cost nothing after they are built, except the salaries of their engineers. Overproduction does not hurt, and stock costs nothing to keep.
5. **Nothing to decide late.** After about day 13 a company has built what it can afford, and the rest of the round is selling.

## 2. Goals

- Prices come from supply and demand of **end customers**, and recover when supply falls.
- Each archetype has its **own business** with its own buildings, inputs and customers, and the companies need each other.
- Running a company costs money every day, so idle capacity and full warehouses hurt.
- The market moves in **cycles and events**, so decisions stay open to the end: expand, hold, switch grades, hedge with contracts, take or repay loans.
- Everything stays deterministic, in the pure engine, and in integer cents.

## 3. Value chain

```
                  ┌──────────── wafers ───────────┐
 world suppliers ─┤                               ▼
                  └─▶ Fab ──wafers──▶ Test lab ──chips──▶ Assembly line ──modules──▶ end customers
                                                  │                         │
                                                  └──HBM stacks─────────────┼──▶ Data center hall ──compute──▶ AI customers
                                                                            └──server modules──▶ Data center hall
```

| Item | Made in | From | Sold to |
|---|---|---|---|
| Wafer | Fab | — (power, engineers) | Chip makers |
| Chip: commodity, server, HBM | Test lab | Wafers | Assemblers, data centers, world |
| Module: consumer DIMM | Assembly line | 8 commodity chips + 1 PCB | Consumer segment |
| Module: server RDIMM | Assembly line | 9 server chips + 1 PCB | Server segment, data centers |
| HBM stack | Assembly line, level 2 | 8 HBM chips + 1 interposer | AI segment, data centers |
| Compute (capacity) | Data center hall | Installed RDIMMs and HBM stacks | AI segment, by contract |

PCBs and interposers come from the world at fixed prices (1 and 20 credits). They are no market items, only a cost of assembling.

Chips keep a smaller world market of their own ("industrial demand"), so a pure chip maker can always sell. Modules and compute are where the margin is, but they need a partner or a second line of business.

## 4. Demand

### 4.1 Segments

The world has three customer segments. Each has a demand in units per day for its product:

| Segment | Product | Base demand per day | Reference price | Elasticity |
|---|---|---|---|---|
| Consumer (PCs, phones) | Consumer DIMM | 1,500 | 22 cr | high (1.5) |
| Server (cloud, enterprise) | Server RDIMM | 800 | 55 cr | medium (1.0) |
| AI (training clusters) | HBM stack | 120 | 260 cr | low (0.5) |
| AI compute | Compute unit-days | 400 | 9 cr | low (0.5) |
| Industrial (chips) | Chips, per grade | as WorldDailyVolume today | as BasePrices today | high (1.5) |

The base demand of a segment scales with the number of companies in the round (×1 at 6 companies, linear), so small and large rounds behave alike.

### 4.2 Price from supply and demand

Each segment keeps a rolling supply: what players and NPCs sold into it over the last three game days. From that the engine computes a **fair price** once per tick:

```
fair = reference × (demand / supply) ^ (1 / elasticity)      clamped to [0.25, 4] × reference
```

The quoted price moves 5 % of the way to the fair price each game hour. Selling more than the segment wants pushes the fair price down at once. When supply falls back, the price recovers within days, not never. Inelastic segments (AI) swing harder, which is what a shortage game wants.

The world bid and ask are a spread of 5 % around the quoted price, as today. The world still buys only up to its demand per day. What it does not take stays in the order book until it expires.

### 4.3 Outside supply

The world also produces: foreign fabs supply 90 % of each segment's demand at round start, so prices start a little above their base. When the quoted price falls below their cost (70 % of the reference price), they cut output by 10 % a day. When it rises above 120 %, they expand by 5 % a day. This puts a soft floor and a soft ceiling under prices. Events can disable outside supply, for example a fab fire or export controls. That is how the famine of the title happens.

### 4.4 Cycles and events

- **Trend:** consumer demand stays flat, server grows 0.5 % a day, AI grows 2 % a day.
- **Cycle:** each segment follows a slow wave of ±20 % with a period of 12 to 20 days and a random phase from the round seed. Booms and busts do not hit all segments at once.
- **Events** from the world event catalog (#15) shift the demand or outside supply of one segment by at most ±30 % for a few days. The LLM writes the story, and the engine picks the numbers within these bounds.
- The **Courier** reports the trend, so players can read the market before it turns.

## 5. Archetypes

Every building stays available to every company, as CONCEPT.md §4.1 promises ("no locked content"). But each archetype starts with the core of its business, and buildings outside it cost 50 % more. Specializing is the normal way to play; integrating is possible but expensive.

| Archetype | Starts with | Core buildings (normal price) | Bonus | Business |
|---|---|---|---|---|
| Fab Startup | office, grid, warehouse, fab | fab, test lab | fab level-ups −25 % | Wafers and chips |
| Module Assembler | office, grid, warehouse, assembly line | assembly line, test lab | 15 % less scrap in assembly | Buys chips, sells modules |
| Broker | office, warehouse level 2 | warehouse, trading desk | fees 0.5 % instead of 2 %, sees the order book depth and segment supply | Trades, stores, closes contracts |
| Data Center | office, grid level 2, data center hall | data center hall, grid | two compute contracts at start | Buys modules, sells compute |

Start capital is adjusted so that every start kit is worth the same, about 10,000 credits plus the value of the starting buildings.

### 5.1 New buildings

| Building | Cost | Build time | Per level | Needs |
|---|---|---|---|---|
| Assembly line | 3,500 cr | 12 h | assembles 200 modules a day (level 2: HBM stacks too) | 400 kW, 2 engineers |
| Data center hall | 8,000 cr | 36 h | 50 slots for installed modules | 3,000 kW, 1 engineer |
| Trading desk | 2,500 cr | 8 h | +2 contract slots, −0.25 % fee | 50 kW, 1 engineer |

### 5.2 Data center

A data center hall holds modules that are installed in it. Installed modules leave the market and the stock:

- one installed server RDIMM yields 1 compute unit a day
- one installed HBM stack yields 12 compute units a day

Installed modules wear out: 2 % fail per day and need replacing. This makes the data center a steady buyer of the modules that other players make. The data center sells compute only by contract, to the AI segment and the AI corporations. Compute cannot be stored.

## 6. Running costs

| Cost | Amount | When |
|---|---|---|
| Salary | 50 cr per engineer a day | midnight, as today |
| Power | 0.20 cr per kW of **used** power a day | midnight; grid capacity costs nothing |
| Maintenance | 0.5 % of a building's cost a day, idle or not | midnight |
| Storage | free up to the warehouse capacity; above it 0.05 cr per unit a day | midnight |
| Interest | see §8 | midnight |

A running fab at level 1 thus costs about 230 credits a day without engineers (200 for power, 30 for maintenance), and a full data center hall about 640. Daily costs are listed in the day report and on the dashboard.

## 7. Contracts

Contracts are the answer to price risk, and the place where reputation matters (#9, #29).

- **Contract board:** each morning the engine offers contracts from segment demand and from the NPC corporations, for example "Omnivore wants 40 HBM stacks a day for 10 days at 240 cr, penalty 30 % of the value per missing day." The engine sets amounts, prices and penalties from the fair price and the company's reputation, and the LLM writes the text. Each company can hold as many contracts as its contract slots allow (2, plus trading desks).
- **Between players:** a player can offer a contract to another one with item, amount per day, price, duration and penalty. The engine escrows nothing but delivers or charges the penalty each day.
- **Delivery:** at midnight the engine takes the daily amount from stock. A full delivery raises reputation by 0.5, and a missed one costs the penalty and 2 reputation points.
- **Reputation** finally matters: it scales the contract prices offered (±10 % from 50 to 0 or 100) and the score, as today.

## 8. Loans

- A company can take a loan of up to 50 % of its company value, in steps of 1,000 credits, for 5, 10 or 20 days.
- Interest is 0.3 % a day, plus 0.1 % for every 10 reputation points below 50, paid at midnight.
- Repaying early is allowed at any time. At maturity the engine takes the rest from capital.
- Debt counts against company value, as CONCEPT.md §4.7 already says.
- If capital is below zero at midnight for two days in a row, the bank sells stock at the world bid until it is not. After that it sells buildings at their book value, the highest level first.

## 9. Late-round decisions

- **Process node:** a fab can switch to a better node for 3× its cost and 3 days of downtime: +30 % chips per wafer. Late in the round this is a gamble that pays off only if the demand holds.
- **Grade switching** costs a test lab half a day, so following the cycle is a choice, not a click.
- **Contracts that run past the round end** are valued at their remaining profit or penalty in the score. Whoever ends the round locked into bad contracts pays for it.

## 10. Score

Company value, the market share and reputation stay the three parts (#63). The market share is measured over all **end-product** sales by value: chips sold to the industrial market, modules, HBM stacks and compute. HBM stacks and compute count double. Wafers count only toward company value.

## 11. Order of work

Each step is playable on its own and checked in simulation before the next:

1. **Demand model:** segments, fair price, outside supply, trend and cycle, for the existing chip market (§4). This fixes the price collapse first.
2. **Running costs:** power, maintenance, storage (§6).
3. **Modules:** assembly line, consumer DIMM, server RDIMM, HBM stack, segment demand for modules (§3, §5.1).
4. **Archetype start kits** and the off-archetype surcharge (§5).
5. **Data center:** hall, installing modules, wear, compute (§5.2).
6. **Contracts:** board, delivery, penalties, reputation (§7).
7. **Loans** (§8).
8. **Process nodes**, grade switching costs, contracts at round end (§9).

The bots, the LLM players (their prompt gets the new rules from the balance constants) and the AI corporations follow each step. The corporations become customers and suppliers in the segments instead of having fixed daily needs.
