package glicko2_test

import (
	"math"
	"testing"

	"github.com/Tibz-Dankan/glicko2"
)

// ── Helpers ────────────────────────────────────────────────────────────────────

// approx asserts that got and want differ by no more than tolerance.
func approx(t *testing.T, label string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s: got %.4f, want %.4f (tolerance ±%.4f)", label, got, want, tolerance)
	}
}

// ── NewRating ─────────────────────────────────────────────────────────────────

func TestNewRating_Defaults(t *testing.T) {
	r := glicko2.NewRating()
	if r.Rating != glicko2.DefaultRating {
		t.Errorf("Rating: got %.0f, want %.0f", r.Rating, glicko2.DefaultRating)
	}
	if r.Deviation != glicko2.DefaultDeviation {
		t.Errorf("Deviation: got %.0f, want %.0f", r.Deviation, glicko2.DefaultDeviation)
	}
	if r.Volatility != glicko2.DefaultVolatility {
		t.Errorf("Volatility: got %.4f, want %.4f", r.Volatility, glicko2.DefaultVolatility)
	}
}

func TestNewPuzzleRating(t *testing.T) {
	r := glicko2.NewPuzzleRating(1760, 80)
	if r.Rating != 1760 {
		t.Errorf("Rating: got %.0f, want 1760", r.Rating)
	}
	if r.Deviation != 80 {
		t.Errorf("Deviation: got %.0f, want 80", r.Deviation)
	}
	if r.Volatility != glicko2.DefaultVolatility {
		t.Errorf("Volatility: got %.4f, want %.4f", r.Volatility, glicko2.DefaultVolatility)
	}
}

// ── IsProvisional ─────────────────────────────────────────────────────────────

func TestIsProvisional(t *testing.T) {
	cases := []struct {
		deviation   float64
		provisional bool
	}{
		{500, true},
		{111, true},
		{110, false},
		{60, false},
		{45, false},
	}
	for _, c := range cases {
		r := glicko2.Rating{Rating: 1500, Deviation: c.deviation, Volatility: 0.09}
		if r.IsProvisional() != c.provisional {
			t.Errorf("Deviation=%.0f: IsProvisional() = %v, want %v",
				c.deviation, r.IsProvisional(), c.provisional)
		}
	}
}

// ── ConfidenceInterval ────────────────────────────────────────────────────────

func TestConfidenceInterval(t *testing.T) {
	r := glicko2.Rating{Rating: 1500, Deviation: 100, Volatility: 0.09}
	lo, hi := r.ConfidenceInterval()
	if lo != 1300 {
		t.Errorf("low: got %.0f, want 1300", lo)
	}
	if hi != 1700 {
		t.Errorf("high: got %.0f, want 1700", hi)
	}
}

// ── ComputeGame — direction of change ─────────────────────────────────────────

// When a player rated 1500 solves a puzzle also rated 1500, the player's
// rating should increase and the puzzle's rating should decrease.
func TestComputeGame_Win_RatingDirection(t *testing.T) {
	player := glicko2.NewRating()
	puzzle := glicko2.NewPuzzleRating(1500, 200)

	newPlayer, newPuzzle := glicko2.ComputeGame(player, puzzle, true, 1.0)

	if newPlayer.Rating <= player.Rating {
		t.Errorf("Player rating should increase on win: before=%.2f after=%.2f",
			player.Rating, newPlayer.Rating)
	}
	if newPuzzle.Rating >= puzzle.Rating {
		t.Errorf("Puzzle rating should decrease when solved: before=%.2f after=%.2f",
			puzzle.Rating, newPuzzle.Rating)
	}
}

// When a player loses (fails the puzzle), the player's rating should drop
// and the puzzle's rating should rise.
func TestComputeGame_Loss_RatingDirection(t *testing.T) {
	player := glicko2.NewRating()
	puzzle := glicko2.NewPuzzleRating(1500, 200)

	newPlayer, newPuzzle := glicko2.ComputeGame(player, puzzle, false, 1.0)

	if newPlayer.Rating >= player.Rating {
		t.Errorf("Player rating should decrease on loss: before=%.2f after=%.2f",
			player.Rating, newPlayer.Rating)
	}
	if newPuzzle.Rating <= puzzle.Rating {
		t.Errorf("Puzzle rating should increase when not solved: before=%.2f after=%.2f",
			puzzle.Rating, newPuzzle.Rating)
	}
}

// ── ComputeGame — RD always decreases after a game ────────────────────────────

// RD should decrease (or stay the same) after playing a game with daysSince=0,
// because new information reduces uncertainty.
func TestComputeGame_RDDecreases_ConsecutiveGames(t *testing.T) {
	player := glicko2.NewRating()
	puzzle := glicko2.NewPuzzleRating(1500, 200)

	newPlayer, _ := glicko2.ComputeGame(player, puzzle, true, 0.0)

	if newPlayer.Deviation >= player.Deviation {
		t.Errorf("RD should decrease after a game (daysSince=0): before=%.2f after=%.2f",
			player.Deviation, newPlayer.Deviation)
	}
}

// ── ComputeGame — upset: easy puzzle vs high-rated player ─────────────────────

// A player rated 2000 losing to a puzzle rated 1000 should drop more than a
// player rated 1500 losing to the same puzzle.
func TestComputeGame_HigherRatedPlayerLosesMore_OnUpset(t *testing.T) {
	puzzle := glicko2.NewPuzzleRating(1000, 80)

	player1500 := glicko2.Rating{Rating: 1500, Deviation: 200, Volatility: 0.09}
	player2000 := glicko2.Rating{Rating: 2000, Deviation: 200, Volatility: 0.09}

	new1500, _ := glicko2.ComputeGame(player1500, puzzle, false, 1.0)
	new2000, _ := glicko2.ComputeGame(player2000, puzzle, false, 1.0)

	drop1500 := player1500.Rating - new1500.Rating
	drop2000 := player2000.Rating - new2000.Rating

	if drop2000 <= drop1500 {
		t.Errorf("Higher-rated player should lose more on upset: drop1500=%.2f drop2000=%.2f",
			drop1500, drop2000)
	}
}

// ── ComputeGame — sanity clamps ───────────────────────────────────────────────

func TestComputeGame_RatingNeverBelowMin(t *testing.T) {
	// Give the player an extreme loss scenario.
	player := glicko2.Rating{Rating: glicko2.MinRating + 1, Deviation: 400, Volatility: 0.09}
	puzzle := glicko2.NewPuzzleRating(4000, 45)

	newPlayer, _ := glicko2.ComputeGame(player, puzzle, false, 30.0)

	if newPlayer.Rating < glicko2.MinRating {
		t.Errorf("Rating below MinRating: got %.2f", newPlayer.Rating)
	}
	if newPlayer.Deviation < glicko2.MinDeviation {
		t.Errorf("Deviation below MinDeviation: got %.2f", newPlayer.Deviation)
	}
	if newPlayer.Volatility < glicko2.MinVolatility {
		t.Errorf("Volatility below MinVolatility: got %.4f", newPlayer.Volatility)
	}
}

func TestComputeGame_RatingNeverAboveMax(t *testing.T) {
	player := glicko2.Rating{Rating: glicko2.MaxRating - 1, Deviation: 400, Volatility: 0.09}
	puzzle := glicko2.NewPuzzleRating(600, 45)

	newPlayer, _ := glicko2.ComputeGame(player, puzzle, true, 30.0)

	if newPlayer.Rating > glicko2.MaxRating {
		t.Errorf("Rating above MaxRating: got %.2f", newPlayer.Rating)
	}
}

// ── ComputeGame — inactivity grows RD ────────────────────────────────────────

// A player who hasn't played in a long time should have a larger effective RD
// before the game than someone who just played (because the fractional period
// decay increases φ before the update).
// We observe this indirectly: the post-game RD after a long gap should be
// higher than after a short gap.
func TestComputeGame_InactivityGrowsRD(t *testing.T) {
	puzzle := glicko2.NewPuzzleRating(1500, 100)
	player := glicko2.Rating{Rating: 1500, Deviation: 60, Volatility: 0.09}

	newActive, _ := glicko2.ComputeGame(player, puzzle, true, 0.0)    // just played yesterday
	newInactive, _ := glicko2.ComputeGame(player, puzzle, true, 365.0) // 1 year inactive

	if newInactive.Deviation <= newActive.Deviation {
		t.Errorf(
			"Inactive player should have larger RD after game: active=%.2f inactive=%.2f",
			newActive.Deviation, newInactive.Deviation,
		)
	}
}

// ── RatingDiff ────────────────────────────────────────────────────────────────

func TestRatingDiff(t *testing.T) {
	before := glicko2.Rating{Rating: 1500, Deviation: 200, Volatility: 0.09}
	after := glicko2.Rating{Rating: 1512, Deviation: 195, Volatility: 0.09}

	diff := glicko2.RatingDiff(before, after)
	if diff != 12 {
		t.Errorf("RatingDiff: got %d, want 12", diff)
	}

	afterLoss := glicko2.Rating{Rating: 1488, Deviation: 195, Volatility: 0.09}
	diffLoss := glicko2.RatingDiff(before, afterLoss)
	if diffLoss != -12 {
		t.Errorf("RatingDiff (loss): got %d, want -12", diffLoss)
	}
}

// ── Glicko-2 paper example ────────────────────────────────────────────────────
//
// The Glicko-2 paper (Glickman, 2012) provides a worked example on page 3.
// Player: r=1500, RD=200, σ=0.06
// Three opponents in one period:
//   1. r=1400, RD=30,  score=1 (win)
//   2. r=1550, RD=100, score=0 (loss)
//   3. r=1700, RD=300, score=0 (loss)
// Expected result: r'≈1464.06, RD'≈151.52, σ'≈0.05999
//
// Our implementation does one game at a time, not batched, so results won't
// be identical. But after applying all three games sequentially the final
// rating should land in a broadly similar range to verify correctness.

func TestComputeGame_PaperExample_Plausible(t *testing.T) {
	player := glicko2.Rating{Rating: 1500, Deviation: 200, Volatility: 0.06}

	// Game 1: beat opponent rated 1400
	opp1 := glicko2.Rating{Rating: 1400, Deviation: 30, Volatility: 0.06}
	player, _ = glicko2.ComputeGame(player, opp1, true, 0.0)

	// Game 2: lost to opponent rated 1550
	opp2 := glicko2.Rating{Rating: 1550, Deviation: 100, Volatility: 0.06}
	player, _ = glicko2.ComputeGame(player, opp2, false, 0.0)

	// Game 3: lost to opponent rated 1700
	opp3 := glicko2.Rating{Rating: 1700, Deviation: 300, Volatility: 0.06}
	player, _ = glicko2.ComputeGame(player, opp3, false, 0.0)

	// After losing two and winning one, rating should have dropped from 1500.
	// Paper says ~1464 for batch; sequential will differ but should be < 1500.
	if player.Rating >= 1500 {
		t.Errorf("Rating should have dropped from 1500: got %.2f", player.Rating)
	}

	// RD should have decreased from 200 (more certainty after 3 games).
	if player.Deviation >= 200 {
		t.Errorf("RD should have decreased from 200: got %.2f", player.Deviation)
	}

	// Rating should be plausibly within a reasonable range.
	if player.Rating < 1350 || player.Rating > 1520 {
		t.Errorf("Rating %.2f is outside plausible range [1350, 1520]", player.Rating)
	}
}

// ── Symmetry: equal-rated player and puzzle ───────────────────────────────────
//
// When a player and puzzle have identical rating and RD, and the player wins,
// the player's gain should equal the puzzle's loss (symmetric update).

func TestComputeGame_Symmetry(t *testing.T) {
	player := glicko2.Rating{Rating: 1500, Deviation: 200, Volatility: 0.09}
	puzzle := glicko2.Rating{Rating: 1500, Deviation: 200, Volatility: 0.09}

	newPlayer, newPuzzle := glicko2.ComputeGame(player, puzzle, true, 0.0)

	playerGain := newPlayer.Rating - player.Rating
	puzzleDrop := puzzle.Rating - newPuzzle.Rating

	approx(t, "symmetric rating change", playerGain, puzzleDrop, 0.01)
}

// ── Multiple consecutive games stabilise RD ───────────────────────────────────

func TestComputeGame_RD_Converges_With_Play(t *testing.T) {
	player := glicko2.NewRating() // starts at RD=500
	puzzle := glicko2.NewPuzzleRating(1500, 150)

	// Play 50 games back to back (0 days gap each).
	for i := 0; i < 50; i++ {
		win := i%2 == 0 // alternate win/loss
		player, _ = glicko2.ComputeGame(player, puzzle, win, 0.0)
	}

	// After 50 games the RD should have converged well below 200.
	if player.Deviation >= 200 {
		t.Errorf("RD should converge after 50 games: got %.2f", player.Deviation)
	}

	// And it should not have collapsed below the minimum.
	if player.Deviation < glicko2.MinDeviation {
		t.Errorf("RD fell below MinDeviation: got %.2f", player.Deviation)
	}
}
