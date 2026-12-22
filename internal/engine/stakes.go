package engine

// StakesValue is the company value up to which spying, lawsuits, rumors and
// poaching cost their listed amounts. Companies grow about fifty-fold over a
// round, so above it the amounts grow with the company; otherwise conflict
// would be free for the leaders by the last week.
const StakesValue = 50_000 * Credit

// Stakes is what a listed amount comes to for the company at its value now.
func Stakes(w *World, c *Company, amount int64) int64 {
	// In credits, so that the product stays far from overflowing.
	return amount * max(StakesValue, Value(w, c)) / Credit / (StakesValue / Credit)
}

// HostileCost is what a listed amount for spying, planting rumors, suing or
// poaching comes to. Above StakesValue it grows half as fast as the company:
// at the full rate a late move cost more than it could ever win.
func HostileCost(w *World, c *Company, amount int64) int64 {
	return (amount + Stakes(w, c, amount)) / 2
}
