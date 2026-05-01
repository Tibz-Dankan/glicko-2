// Package glicko2 implements the Lichess-flavoured Glicko-2 rating system.
//
// # Background
//
// Standard Glicko-2 (Glickman, 2012) updates ratings in bulk at the end of
// discrete "rating periods". This is impractical for a web application where
// you want ratings to update immediately after every game.
//
// Lichess solves this with a fractional rating-period modification:
// instead of advancing exactly one full period per game, the elapsed fraction
// is computed from the real time that has passed since the player's last game.
// The only formula affected is the pre-game RD decay (Step 6 of the paper):
//
//	Standard:  φ* = √(φ² + σ²)
//	Lichess:   φ* = √(φ² + t·σ²)   where t = elapsedDays × RatingPeriodsPerDay
//
// Source references:
//   - lichess-org/lila: modules/rating/src/main/glicko2/RatingCalculator.scala
//   - Original Java base by Jeremy Gooch (goochjs/glicko2)
//   - niklasf's explanation: github.com/lichess-org/lila/discussions/13738
//   - Glicko-2 paper: http://www.glicko.net/glicko/glicko2.pdf
//
// # Usage
//
//	player := glicko2.NewRating()
//	puzzle := glicko2.Rating{Rating: 1700, Deviation: 90, Volatility: 0.09}
//
//	newPlayer, newPuzzle := glicko2.ComputeGame(player, puzzle, true, 1.5)
//
//	fmt.Printf("Player: %.0f ± %.0f\n", newPlayer.Rating, newPlayer.Deviation)
//	fmt.Printf("Puzzle: %.0f ± %.0f\n", newPuzzle.Rating, newPuzzle.Deviation)
package glicko2

import "math"

// ── Constants ──────────────────────────────────────────────────────────────────

const (
	// DefaultRating is the rating assigned to every new player and new puzzle.
	DefaultRating = 1500.0

	// DefaultDeviation is the Rating Deviation (RD) for a brand-new player.
	// Lichess sets this to 500 so that early ratings move quickly toward
	// the player's true strength.
	DefaultDeviation = 500.0

	// DefaultVolatility (σ) is the starting volatility for a new player.
	// Lichess uses 0.09, slightly above the paper's suggested 0.06, to allow
	// new players' ratings to adjust faster.
	DefaultVolatility = 0.09

	// Tau (τ) is the system constant that constrains how rapidly volatility
	// can change. Larger τ allows more volatility change per game.
	// Lichess value: 0.75.
	tau = 0.75

	// RatingPeriodsPerDay is the Lichess-specific constant that converts
	// real elapsed days into fractional Glicko-2 rating periods.
	// Value 0.21436 is tuned so that an inactive player's RD grows from
	// 60 to 110 over one full year of inactivity.
	RatingPeriodsPerDay = 0.21436

	// scaleFactor converts between the Glicko-1 scale (centred on 1500)
	// and the internal Glicko-2 μ/φ scale (centred on 0).
	// Derived from the paper: scaleFactor = 400 / ln(10) ≈ 173.7178.
	scaleFactor = 173.7178

	// convergenceTolerance is the precision target for the iterative
	// volatility update (Step 5, Illinois algorithm).
	convergenceTolerance = 0.000001

	// MinRating / MaxRating are sanity clamps applied after every update.
	MinRating = 600.0
	MaxRating = 4000.0

	// MinDeviation / MaxDeviation are sanity clamps for RD.
	MinDeviation = 45.0
	MaxDeviation = 500.0

	// MinVolatility / MaxVolatility are sanity clamps for σ.
	MinVolatility = 0.01
	MaxVolatility = 0.1
)

// ── Types ──────────────────────────────────────────────────────────────────────

// Rating holds all three Glicko-2 components for a single player or puzzle.
// All three fields must be persisted between games; losing Volatility breaks
// the calculation on the next attempt.
type Rating struct {
	// Rating is on the familiar Glicko-1 / Elo scale (e.g. 1500).
	Rating float64

	// Deviation is the Rating Deviation (RD) on the Glicko-1 scale (e.g. 350).
	// Lower values mean a more confident, stable rating.
	// Shown to users as the "±" confidence band: true strength lies within
	// Rating ± 2·Deviation with ~95% probability.
	Deviation float64

	// Volatility (σ) measures the expected fluctuation of a player's
	// performance. Typically in the range 0.06–0.09. Not shown to users.
	// Must be stored and loaded on every game.
	Volatility float64
}

// NewRating returns a Rating initialised with Lichess default values.
// Use this for every new user account and every freshly imported puzzle.
func NewRating() Rating {
	return Rating{
		Rating:     DefaultRating,
		Deviation:  DefaultDeviation,
		Volatility: DefaultVolatility,
	}
}

// NewPuzzleRating returns a Rating suitable for an imported Lichess puzzle
// that already has a known rating and deviation from the CSV database.
// Volatility is set to the Lichess default.
func NewPuzzleRating(rating, deviation float64) Rating {
	return Rating{
		Rating:     rating,
		Deviation:  deviation,
		Volatility: DefaultVolatility,
	}
}

// IsProvisional reports whether this rating is still considered provisional.
// Lichess considers a rating provisional when RD > 110 (roughly fewer than
// ~20 games played from the default starting point).
func (r Rating) IsProvisional() bool {
	return r.Deviation > 110
}

// ConfidenceInterval returns the 95% confidence interval [low, high] for
// the player's true strength: Rating ± 2·Deviation.
func (r Rating) ConfidenceInterval() (low, high float64) {
	return r.Rating - 2*r.Deviation, r.Rating + 2*r.Deviation
}

// ── Public API ─────────────────────────────────────────────────────────────────

// ComputeGame calculates updated ratings for both the player and the puzzle
// after a single puzzle attempt. This is the primary entry point.
//
// Parameters:
//   - player: the player's current rating loaded from user_puzzle_ratings
//   - puzzle: the puzzle's current rating loaded from the puzzles table
//   - win: true if the player solved the puzzle correctly, false otherwise
//   - daysSinceLastGame: days elapsed since this player's previous puzzle
//     attempt. Pass 0.0 if this is their very first puzzle.
//
// Returns the updated player and puzzle ratings. Both should be persisted
// to the database immediately after this call.
func ComputeGame(player, puzzle Rating, win bool, daysSinceLastGame float64) (newPlayer, newPuzzle Rating) {
	score := 0.0
	if win {
		score = 1.0
	}

	// Player result: 1.0 if they won, 0.0 if they lost.
	// Puzzle result: the inverse (puzzle "wins" when player fails).
	newPlayer = computeSingleResult(player, puzzle, score, daysSinceLastGame)
	newPuzzle = computeSingleResult(puzzle, player, 1.0-score, 0.0)

	return newPlayer, newPuzzle
}

// RatingDiff returns the integer rating change between an old and new Rating.
// Useful for displaying "+12" or "-8" to the user after a puzzle attempt.
func RatingDiff(before, after Rating) int {
	return int(math.Round(after.Rating - before.Rating))
}

// ── Internal implementation ────────────────────────────────────────────────────

// computeSingleResult applies the full Glicko-2 update (Steps 1–7 of the
// paper, with Lichess's fractional-period modification in Step 6) for a
// single player against a single opponent with a single result.
func computeSingleResult(player, opponent Rating, score, daysSinceLastGame float64) Rating {

	// ── Steps 1 & 2: Convert to internal Glicko-2 scale ──────────────────────
	// The paper works on a scale centred on 0 with much smaller numbers.
	mu := toG2(player.Rating)
	phi := toG2RD(player.Deviation)
	sigma := player.Volatility

	muJ := toG2(opponent.Rating)
	phiJ := toG2RD(opponent.Deviation)

	// ── Step 3: Compute the variance v and the improvement estimate delta ─────
	gVal := g(phiJ)
	E := expectedScore(mu, muJ, phiJ)

	// v is the estimated variance of the player's rating based on this game.
	v := 1.0 / (gVal * gVal * E * (1.0 - E))

	// delta is the estimated improvement in rating.
	delta := v * gVal * (score - E)

	// ── Step 5: Update the volatility σ (iterative Illinois algorithm) ────────
	newSigma := updateVolatility(phi, sigma, delta, v)

	// ── Step 6: Update the RD — Lichess fractional-period modification ────────
	// Standard Glicko-2: phi* = sqrt(phi² + sigma²)
	// Lichess modification: phi* = sqrt(phi² + t·sigma²)
	// where t = elapsed days × RatingPeriodsPerDay
	elapsedPeriods := daysSinceLastGame * RatingPeriodsPerDay
	phiStar := calculatePreRatingPeriodRD(phi, newSigma, elapsedPeriods)

	// ── Step 7: Compute new φ' and μ', then convert back ─────────────────────
	phiNew := 1.0 / math.Sqrt(1.0/(phiStar*phiStar)+1.0/v)
	muNew := mu + phiNew*phiNew*gVal*(score-E)

	return Rating{
		Rating:     clamp(toG1(muNew), MinRating, MaxRating),
		Deviation:  clamp(toG1RD(phiNew), MinDeviation, MaxDeviation),
		Volatility: clamp(newSigma, MinVolatility, MaxVolatility),
	}
}

// g computes g(φ) from Step 3 of the Glicko-2 paper.
// It reduces the impact of opponents with high RD (uncertain rating).
func g(phi float64) float64 {
	return 1.0 / math.Sqrt(1.0+3.0*phi*phi/(math.Pi*math.Pi))
}

// expectedScore computes the expected score E(s|μ,μⱼ,φⱼ) from Step 3.
// This is the probability of beating an opponent with rating μⱼ and RD φⱼ.
func expectedScore(mu, muJ, phiJ float64) float64 {
	return 1.0 / (1.0 + math.Exp(-g(phiJ)*(mu-muJ)))
}

// calculatePreRatingPeriodRD is the Lichess modification of Glicko-2 Step 6.
//
// Standard paper formula (one full period):
//
//	φ* = √(φ² + σ²)
//
// Lichess fractional-period formula:
//
//	φ* = √(φ² + t·σ²)   where t is the number of elapsed rating periods
//
// For t=0 (consecutive games with no time gap), φ* = φ (no RD decay).
// For t=1 (one full rating period, ~4.66 days), this matches the paper exactly.
// For t>1 (inactive player), RD grows proportionally to inactivity.
func calculatePreRatingPeriodRD(phi, sigma, elapsedPeriods float64) float64 {
	return math.Sqrt(phi*phi + elapsedPeriods*sigma*sigma)
}

// updateVolatility implements Step 5 of the Glicko-2 paper: the iterative
// algorithm to find the new volatility σ'. Uses the Illinois root-finding
// method for guaranteed convergence.
func updateVolatility(phi, sigma, delta, v float64) float64 {
	// Step 5.1: Set initial values for the iteration.
	a := math.Log(sigma * sigma) // a = ln(σ²)

	// The function f whose root we seek (from the paper, Step 5.4).
	f := func(x float64) float64 {
		eX := math.Exp(x)
		d := phi*phi + v + eX
		return (eX*(delta*delta-d))/(2.0*d*d) - (x-a)/(tau*tau)
	}

	// Step 5.2: Find the initial bracket [A, B] such that f(A) and f(B)
	// have opposite signs.
	A := a
	var B float64
	if delta*delta > phi*phi+v {
		B = math.Log(delta*delta - phi*phi - v)
	} else {
		// Walk left until f changes sign.
		k := 1.0
		for f(a-k*tau) < 0 {
			k++
		}
		B = a - k*tau
	}

	// Step 5.3: Illinois algorithm (a variant of regula falsi).
	// Converges faster than bisection and is guaranteed to find the root.
	fA := f(A)
	fB := f(B)

	for math.Abs(B-A) > convergenceTolerance {
		C := A + (A-B)*fA/(fB-fA)
		fC := f(C)

		if fC*fB <= 0 {
			A = B
			fA = fB
		} else {
			fA /= 2.0
		}
		B = C
		fB = fC
	}

	// Step 5.4: Return σ' = e^(A/2).
	return math.Exp(A / 2.0)
}

// ── Scale conversion helpers ───────────────────────────────────────────────────

// toG2 converts a Glicko-1 rating r to the internal Glicko-2 μ scale.
func toG2(r float64) float64 { return (r - DefaultRating) / scaleFactor }

// toG2RD converts a Glicko-1 RD to the internal Glicko-2 φ scale.
func toG2RD(rd float64) float64 { return rd / scaleFactor }

// toG1 converts an internal Glicko-2 μ back to the Glicko-1 rating scale.
func toG1(mu float64) float64 { return mu*scaleFactor + DefaultRating }

// toG1RD converts an internal Glicko-2 φ back to the Glicko-1 RD scale.
func toG1RD(phi float64) float64 { return phi * scaleFactor }

// clamp constrains v to the range [min, max].
func clamp(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
