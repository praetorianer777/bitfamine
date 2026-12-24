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
| Consumer (PCs, phones) | Consumer DIMM | 1,500 | 27 cr | high (1.5) |
| Server (cloud, enterprise) | Server RDIMM | 800 | 68 cr | medium (1.0) |
| AI (training clusters) | HBM stack | 120 | 280 cr | medium (1.0) |
| AI compute | Compute unit-days | 3,000 | 9 cr | medium (1.0) |
| Industrial (chips) | Chips, per grade | as WorldDailyVolume today | as BasePrices today | high (1.5) |

The base demand of a segment scales with the number of companies in the round (×1 at 6 companies, linear), so small and large rounds behave alike.

### 4.2 Price from supply and demand

Each segment keeps a rolling supply: what players and NPCs sold into it over the last three game days. From that the engine computes a **fair price** once per tick:

```
fair = reference × (demand / supply) ^ (1 / elasticity)      clamped to [0.25, 4] × reference
```

The quoted price moves 2 % of the way to the fair price each game hour, times the round's speed. At 5 % and an elasticity of 0.5 for AI goods, HBM jumped from 83 to 29 cr within a third of a day in a played round, and the final ranking was a lottery. Selling more than the segment wants pushes the fair price down at once. When supply falls back, the price recovers within days, not never. AI goods once had an elasticity of 0.67. In round 7 that took HBM chips from 15 to 66 cr and back within two days, which outweighed every decision about buildings; since then they react like server goods. With companies that hold goods back whenever the outlook rises, the price of HBM chips moves by a factor of about 3 in a round instead of 6.

The world bid and ask are a spread of 5 % around the quoted price, as today. The world still buys only up to its demand per day. What it does not take stays in the order book until it expires. A sell order with `standing` has no amount: it offers whatever the company has beyond its contracts and the input of its own labs and lines, at the world's bid but not below its limit, until it is cancelled. In four played rounds hundreds of units piled up unnoticed because the bid had fallen below a limit or an order had run out. A buy order for more than the company can pay for or store takes up what it can and keeps the rest waiting (`waiting`, `waiting_for`). Waiting units join as sales bring money in or room frees up, but the running costs the day has run up so far are left untouched; the same goes for constructions, research and megaproject stages that wait for money. With the whole day's costs kept back, two players of round 13 could not buy wafers for most of the first day. A sell order for more than the stock waits for the goods in the same way; its contracts take theirs first, and three ticks' worth of input stays for its own labs and lines. In round 11 lines built before their lab got no chips for days, because buildings run in the order they were built.

### 4.3 Outside supply

The world also produces: foreign fabs supply 90 % of each segment's demand at round start, so prices start a little above their base. When the quoted price falls below their cost (70 % of the reference price), they cut output by 10 % a day. When it rises above 120 %, they expand by 5 % a day. This puts a soft floor and a soft ceiling under prices. Events can disable outside supply, for example a fab fire or export controls. That is how the famine of the title happens.

The world trades with everyone whose limit its quote satisfies, always at the quote. When it cannot take or deliver everything, each company gets the same share, whatever its limit, and what one cannot use goes to the others. Companies trade with each other at the older order's price, but never below the world's bid: a low limit means "sell at the world's price", not a gift to whoever finds it first. Cheaper deals between companies go through contracts.

### 4.4 Cycles and events

- **Trend:** consumer demand stays flat, server grows 0.5 % a day, AI grows 2 % a day and compute 3 %. No segment grows beyond four times its start volume.
- **Cycle:** each segment follows a slow wave of ±20 % with a period of 12 to 20 days and a random phase from the round seed. Booms and busts do not hit all segments at once.
- **Events** from the world event catalog (#15) shift the demand or outside supply of one segment by at most ±30 % for a few days. The LLM writes the story, and the engine picks the numbers within these bounds.
- All of this runs at the **round's speed**, like production: at speed 5 a day brings five days of trend, of the cycle, of price reaction and of the outside suppliers' answer. Only compute, which is sold four times a day at any speed, keeps its three-day average, so that every sale still counts at the next one.
- The **Courier** reports the trend, so players can read the market before it turns.

## 5. Archetypes

Every building stays available to every company, as CONCEPT.md §4.1 promises ("no locked content"). But each archetype starts with the core of its business, and buildings outside it cost 25 % more. Specializing is the normal way to play; integrating is possible but expensive.

| Archetype | Starts with | Core buildings (normal price) | Bonus | Business |
|---|---|---|---|---|
| Fab Startup | office, grid, warehouse, fab | fab, test lab | fabs −10 % | Wafers and chips |
| Module Assembler | office, grid, warehouse, assembly line | assembly line, test lab | no scrap in assembly (others lose 15 % of the chips) | Buys chips, sells modules |
| Broker | office, warehouse level 2 | warehouse, trading desk | fees 0.5 % instead of 2 %, 5 % of what the other companies sell to the world (split among brokers), 6 contract slots instead of 3 | Trades, stores, closes contracts |
| Data Center | office, warehouse, grid level 2, data center hall | data center hall, grid | two compute contracts at start (not built yet) | Buys modules, sells compute |

Start capital is adjusted so that every start kit is worth 15,000 credits in the score, cash plus the starting buildings at their book value (half their cost). Archetypes without a fab get a bonus on top: 4,000 credits for a module assembler, 2,000 for a broker and for a data center (with 5,000 a data center bot more than doubled its value in fast rounds). A data center also starts with 15 HBM stacks in its hall: it earns nothing before the first ones, and in round 13 it lost touch on the first two days. In round 8 everyone ended up building fabs, but the fab startups had twice the value of the others by the second day and kept it; the surcharge was 50 % then. A fab startup starts with about 9,550 credits in cash, a module assembler with 14,500, a broker with 14,575. The surcharge applies to producers only (fab, test lab, assembly line, hall); support buildings cost everyone the same. NPC corporations build nothing and pay no surcharge.

### 5.1 New buildings

| Building | Cost | Build time | Per level | Needs |
|---|---|---|---|---|
| Assembly line | 3,500 cr | 12 h | assembles 200 modules a day (level 2: HBM stacks too) | 400 kW, 2 engineers |
| Data center hall | 8,000 cr | 90 min | 50 slots for installed modules | 3,000 kW, 1 engineer |
| Trading desk | 2,500 cr | 8 h | +2 contract slots, −0.25 % fee | 50 kW, 1 engineer |

### 5.2 Data center

A data center hall holds modules that are installed in it. Installed modules leave the market and the stock:

- one installed server RDIMM yields 2 compute units a day (1 left a full hall of RDIMMs below its power bill)
- one installed HBM stack yields 12 compute units a day

Installed modules wear out: 1.5 % fail per day, times the round's speed, and need replacing. This makes the data center a steady buyer of the modules that other players make. Compute cannot be stored and is not traded on the exchange. Compute contracts (with the AI corporations, which rent up to 400 and 200 units a day, or with players) are delivered at midnight, and what they need is held back. The AI segment buys the rest four times a day at its bid, each time up to a quarter of its daily demand, half of it from data centers first; what it does not take is lost. With one sale a day a data center had no money for the first days, and in rounds 11 and 12 the halls of the other companies crowded it out: it came last both times. A hall draws power by the slots in use. Installed modules count toward company value at the world bid; compute sales count toward the market share.

## 6. Running costs

| Cost | Amount | When |
|---|---|---|
| Salary | 50 cr per engineer a day | midnight, as today |
| Power | 0.20 cr per kW of **used** power a day | midnight; grid capacity costs nothing |
| Maintenance | 0.5 % of a building's cost a day, idle or not | midnight |
| Storage | free up to the warehouse capacity; above it 0.05 cr per unit a day | midnight |
| Interest | see §8 | midnight |

All of these run at the round's speed, like production and demand: at speed 5 a day costs five times as much.

A running fab at level 1 thus costs about 230 credits a day without engineers (200 for power, 30 for maintenance), and a full data center hall about 640. Daily costs are listed in the day report and on the dashboard.

## 7. Contracts

Contracts are the answer to price risk, and the place where reputation matters (#9, #29, #69). A contract is **data, not prose**. It consists of a fixed set of terms, each one a number or an id. The engine checks the terms, executes them at midnight and charges the penalties by rule. Negotiating means changing terms; the text written alongside is only color. Players, bots, Qwen players and the AI corporations all negotiate over the same terms.

### 7.1 Terms

| Term | Meaning | Bounds |
|---|---|---|
| `seller`, `buyer` | the two companies; one of them makes the offer | different companies of the round |
| `item` | what is delivered | a market item |
| `units_per_day` | delivered at every midnight | 1 to 100,000 |
| `days` | number of deliveries | 1 up to the days left in the round |
| `start_in_days` | midnights to wait before the first delivery: 0 means the coming midnight | 0 to 7 |
| `price` | credits per unit, in cents | 1 to the maximum order price |
| `prepay_bps` | share of the total value the buyer pays at signing, in basis points | 0 to 5,000 (50 %) |
| `penalty_per_unit` | what the seller pays the buyer for each unit missing at a delivery, in cents | 0 to 10 × `price` |
| `breach_after` | after this many deliveries in a row with a shortfall, the contract counts as broken | 1 to `days` |
| `exit_fee` | what the party pays the other one if it breaks or cancels the contract, in cents | 0 to the total value |

The total value is `units_per_day × days × price`.

### 7.2 Negotiation

- **Offer:** a company sends an offer with the terms and an optional message of at most 280 characters. The offer goes to the other party only and expires after one game day.
- **Answers:** the receiving company can do one of these:
  - *accept*, which makes the offer a contract
  - *reject* it
  - *counter* with changed terms, which closes the old offer and opens a new one in the other direction
- **Limits:**
  - A negotiation (one thread of offers and counters) ends after 6 offers.
  - A company has at most 10 open offers.
  - The sender can withdraw an offer until it is answered.
- **Acceptance:** the engine checks the terms against the bounds and the situation at that moment. The buyer must be able to pay the prepayment, and both companies must have a free contract slot (3, brokers 6). A company without a free slot cannot send offers, and the offer list says when a party has none. Then it moves the prepayment from buyer to seller.

### 7.3 Execution

At every midnight, before salaries, the engine goes through each active contract whose first delivery is due:

1. It moves `min(units_per_day, seller's stock)` from the seller to the buyer. If the stock is short, goods come back from the seller's own sell orders, the dearest first: in two played rounds goods waiting in an order cost sellers a penalty they did not see coming.
2. The buyer pays for the delivered units, minus the prepaid share. A buyer without money goes into the red, as with salaries.
3. For every missing unit the seller pays `penalty_per_unit` to the buyer.
4. A delivery with a shortfall extends the run of shortfalls, and a full one resets it. Once the run reaches `breach_after`, the contract is **broken**:
   - The seller pays the `exit_fee`.
   - The seller refunds the prepayment for the deliveries not yet made.
   - The seller loses 3 reputation points.
5. After the last delivery the contract is **fulfilled**. A party gains 1 reputation point if the goods that changed hands were worth at least 2,000 credits (more above a company value of 50,000, at most 10,000; what counts is the company value at signing if that is lower) and no other contract between the two brought it reputation in the last 3 days. A buyer that had no room for goods that were due gains none.

What a company owes at the coming midnight is held back from its own test labs and assembly lines.

Either party can **cancel** an active contract at any time. It pays the `exit_fee` to the other party and loses 2 reputation points. If the seller cancels, it also refunds the unearned prepayment.

Each step emits events for both parties, so the dashboard shows deliveries, payments, penalties and breaches.

### 7.4 Who negotiates how

- **Players** use the contract page: they pick a company, fill in the terms and answer offers in their inbox.
- **Bots** decide by rule. They accept when price, amount and penalties lie within their reservation values for the item, counter halfway toward them, and give up after three rounds.
- **AI corporations** negotiate through the LLM within a **deal envelope** (CONCEPT.md §5.4).
  - The engine derives the envelope from their persona, which sets:
    - which items they buy or sell
    - their price limit, set from the fair price
    - the most units per day, from their daily need or output
    - the longest term
    - the least penalty they demand
    - the most prepayment they pay or want
  - The LLM answers each offer with accept, reject or counter, the new terms and a message in character. The schema bounds every term to the envelope, so a deal outside the envelope cannot be expressed.
  - Without the LLM, the bot rule answers within the same envelope.
  - The corporations also make offers of their own on their turns: at most one a day, to player companies only. They never open a second negotiation with a partner about an item while one is open or a contract about it runs, and they skip partners without a free contract slot. The LLM picks a partner and the terms within the envelope, or places an order instead. Without the LLM, the corporation sends the rule's draft: its ideal price, five days, its most units a day, a 10 % prepayment and a penalty of half the price.
- **Qwen players** see their contracts and their open offers in their situation. On each turn they may offer one contract to any company, NPC corporations included, within the envelope their books allow, next to their other actions. They answer offers to them like the corporations do, through the LLM between turns, and the engine checks everything like a person's.
- An offer to a party without a free contract slot is rejected by rule, since accepting it would be refused.

### 7.5 Reputation

Reputation scales the prices the AI corporations offer by ±10 %, from reputation 50 toward 0 or 100. It also enters the score, as today.

## 8. Loans

- A company can take a loan of up to 50 % of its company value, in steps of 1,000 credits, for 5, 10 or 20 days.
- Interest is 0.3 % a day, plus 0.1 % for every 10 reputation points below 50, paid at midnight.
- Repaying early is allowed at any time. At maturity the engine takes the rest from capital.
- Debt counts against company value, as CONCEPT.md §4.7 already says.
- If capital is below zero at midnight for two days in a row, the bank sells stock at the world bid until it is not. After that it sells buildings at their book value, one top level at a time, the most valuable first. Office, warehouse and grid go last, since without them nothing else runs.

## 9. Late-round decisions

- **Process node:** a fab can switch to a better node for 3× its cost and 3 days of downtime. Afterwards it yields 30 % more: wafers are one item, so the fab makes 30 % more of them, which is the same as 30 % more chips per wafer of its old output. Late in the round this is a gamble that pays off only if the demand holds.
- **Grade switching** costs a test lab half a day, so following the cycle is a choice, not a click.
- **Contracts that run past the round end** are valued at their remaining profit or penalty in the score: for each open delivery the seller gains the price (less the prepaid share it already holds) minus the world bid, and the buyer the reverse. Whoever ends the round locked into bad contracts pays for it.

### 9.1 Research

Four programs give money a use late in the round (internal/engine/research.go). A company works on one at a time. The first level costs 3,000 cr and each further one twice as much, up to level 5 (93,000 cr in all). Level n takes n × 12 hours, divided by the round's speed. Half of what was paid counts as company value.

| Program | Effect per level |
|---|---|
| Process technology | producers make 8 % more |
| Efficiency | salaries, power and maintenance −10 % |
| Brand | the world pays 2 % more for what the company sells to it; never enough to make buying from the world and selling back pay |
| Planning | constructions take 10 % less time; levels 3 and 5 add a construction site |

A spy sent after research copies one level of the program in which the target is furthest ahead, at most once a day. The victim keeps its level, and a stolen one does not count as company value. A spy caught with research is evidence worth half of what the level costs.

### 9.2 Campaigns and stakes

In a played round the leaders held a third of their value in cash late on: the world's demand was full and nothing worth buying was left. Two things take that money:

- **Campaign** (internal/engine/campaign.go): `campaign {item}` wins the company customers of its own. For 3 days (divided by the round's speed, at least one day) they buy, from it alone, 20 % of the world's demand for the item a day, compute included, on top of its share of everyone else's demand. It costs 60 % of what they can buy at the bid the outlook expects; at today's bid, a campaign before an announced rise was a bargain. It pays for a company with more goods than the world takes from it and is wasted otherwise. A first version raised the demand for all sellers; since the world splits its demand evenly, no player ever held enough of a market for that to pay.
- **Stakes:** shares of other companies (CONCEPT.md §4.5) count in the score at their part of the company's value. Right after buying, a stake counts less than it cost: about 80 % while the target holds all its shares, under 60 % once others hold a third. So a stake pays only when the company grows.

Bots run campaigns; LLM players do too, and buy stakes below the public notice.

### 9.3 Megaproject

In two played rounds the leaders ended with more than a million credits and nothing to decide from about the middle on. The megaproject (internal/engine/megaproject.go) takes that money: `megaproject` starts the next of seven stages. Stage *n* costs *n* × 50,000 cr and takes 36 hours (divided by the round's speed, so it fits between two visits); only one runs at a time. Finished stages bring from 8 up to 63 points, growing like their cost, 250 together. With five stages for 150 points, nearly half of all value was still idle cash at the end of round 10, while the market share told the companies apart by only 20 of its 250 points. Three quarters of the cost count as company value (two thirds until round 13, whose players found the late stages hardly worth it), so the points alone trade value for points, and for the leader, whose value points are capped, money was still worth nothing. So every finished stage also brings partners: for the rest of the round they buy 10 % of an average company's share of the world's demand for every item, at the bid. They do not press on the price, so the project takes nothing from rivals. On the round's last day any amount can go into the next stage (`megaproject` with `amount`) and brings its part of the points: with whole stages only, all five players of round 11 had nothing to decide on that day. What the company cannot pay yet follows as sales bring it in, and what exceeds one stage goes into the next. A stage still under way at the end brings nothing, so a company has to begin early enough; the engine refuses one that would not be done in time. A stage the company cannot pay for yet waits for the money, like constructions and research (`cancel_megaproject` drops it).

### 9.4 Pausing and outlooks

- A producer with too little power or too few engineers runs at the part it has them for (`short_of`, `share`) and stands still only without any. `hire` counts offices still being built or queued: engineers without room or pay yet wait (`cancel_hiring` drops them).
- `install` for more modules than are in stock, or for a hall still being built, waits for them (`to_install`, dropped with `cancel_install`). A full hall takes up to as many modules again as spares, which replace worn ones. `upgrade` with a `queue_id` queues further levels of a building that is itself still queued.
- `limit_output` lets a producer make only part of its output, at that part of the power. A running line takes all the chips it can, and four of five players of round 12 paused and resumed lines every turn to have some left to sell.
- `pause` and `resume` stop and restart a producer. While paused it uses no goods, power or engineers; maintenance goes on. Without it players fired engineers to stop a lab that turned wafers into cheaper chips.
- Every price shows where it will be in 24 hours (less in faster rounds, at least 8) halfway between two cases: companies go on selling what they sold in the last such period, or they sell what they make and hold in stock. The range spans both cases and 50 % of the world's demand beyond them, and its upper end takes running campaigns to be renewed: compute left the range twice in round 13 because they were. The first version kept the averaged supply fixed; in round 6 that said 214 for HBM stacks and 357 came, because nobody was selling anymore. The second one went by the latest sales alone; in round 7 everyone held HBM chips back because of the outlook, it promised 78 to 82, and then all sold and 49 came. An expected move of 25 % or more is reported in the news (`price_outlook`), once a day per item and direction. World events are announced 8 hours before they start.
- A lab or line can be set to what only the level under way or in the queue allows. It switches when that level is done; cancelling the construction drops the choice.
- Constructions and research without the money for them wait and start when a sale has paid.
- Halls warn when the world will not take all of the compute made until midnight.

### 9.5 Tenders

After five played rounds all players wanted a second decision for the late game besides the megaproject, and most companies built the same things. From the middle of the round on, corporations put out big orders every midnight (internal/engine/tender.go): one a day at speed 1, two in faster rounds, as long as the goods can still be delivered before the end. An order asks for 40 % of the world's daily demand for one chip or module, never the same item within two days.

- **Bidding:** `bid_tender {tender_id, price}` is a sealed bid of at most 130 % of the world's bid at the announcement. Everyone sees how many companies have bid, but not who or how much; a spy on the mission `plans` brings the target's open bids. A bid holds back a deposit of 20 % of the order. It can be changed, or withdrawn with `withdraw_bid`, until bidding ends after 12 hours. The cheapest bid wins, the earliest among equals. Who still owes an order gets no second one and the next in line wins: in round 15 one company won the first four, and nobody had to choose what to bid on. Of two tenders awarded together, the one announced first counts.
- **Delivery:** every tick, what the winner has beyond its contracts and its own production's needs goes to the order at its price, without pressing on the world's price. When it wins, and again on the due date, goods are taken back from its sell orders. The order is due 48 hours after the announcement.
- **Result:** a complete order returns the deposit and brings 2 reputation and its part of the 100 tender points: all of it at the world's bid at the announcement or above, below that in proportion to the price. With all points at any price, rounds 15 and 16 saw orders go for as little as a third of the world's price, as an auction of points instead of goods. Otherwise the deposit and 5 reputation are lost; what was delivered stays paid.

Bots bid a tenth below the world's bid when stock and production suffice. LLM players see the tenders and may bid. Spies report at once, not at the next tick, so their report still helps in the last hours of bidding.

### 9.6 Focus

All companies ended up making everything: every building paid back within a day and no choice ruled out another. From the middle of the round on, `choose_focus {focus}` specialises a company once and for good (internal/engine/focus.go). The choice is public.

| Focus | Gains | Costs |
|---|---|---|
| `mass`, mass producer | 10 % more output; customers of its own for wafers, commodity and server chips and consumer DIMMs, 30 % of an average share of the world demand | the world pays 10 % less for HBM chips and stacks |
| `tech`, technology leader | the world pays 20 % more for HBM chips and modules it made itself | buildings and upgrades cost 25 % more |
| `trade`, trading house | customers of its own for everything, 25 % of an average share; two tender orders at once; 3 more contract slots; corporations pay 10 % more per delivery | 10 % less output |

The premium for technology leaders is limited to units they made. Together with the brand it is higher than the world's spread, so buying and selling back would otherwise make money. The surcharge on buildings counts neither in the company's value nor for refunds.

In the simulation each kind of company gains most from another focus: fab companies from `mass` (about a fifth more value), the module assembler from `tech`, broker and data center from `trade`, the latter two only a little. At first `mass` had 20 % more output and 50 % for its customers, and brought a fab company 40 % more value. Bots choose by archetype; LLM players choose themselves.

## 10. Score

Of 1,000 points, up to 500 are for company value, 75 for the market share, 250 for the megaproject, 75 for reputation and 100 for tenders (#63). Whoever delivers all tenders of the round gets all 100, but no more than 25 for one; the points came from market share and reputation, of which every company had about the same. Goods count at the world bid up to a day's demand per company, half for two more days' demand and a tenth beyond, so hoarding what nobody buys does not pay. The market share is measured over all **end-product** sales by value: chips sold to the industrial market, modules, HBM stacks and compute. HBM stacks and compute count double. What a company bought of an item counts against its sales of it, so buying and selling back earns no share. Wafers count only toward company value.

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
