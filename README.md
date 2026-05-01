# glicko2

A Go implementation of the **Lichess-flavoured Glicko-2** rating system —
the exact same rating logic used by [lichess.org](https://lichess.org) to
rate chess puzzle attempts.

---

## What makes this different from standard Glicko-2?

Standard Glicko-2 (Glickman, 2012) updates ratings in bulk at the end of
discrete "rating periods". This is impractical for web applications where
ratings should update immediately after every game.

Lichess solves this with **fractional rating periods**: the elapsed fraction
of a rating period is computed from the real time since the player's last game.
Only one formula changes — the pre-game RD decay (Step 6 of the paper):

```
Standard:  φ* = √(φ² + σ²)
Lichess:   φ* = √(φ² + t·σ²)   where t = elapsedDays × 0.21436
```

The constant `0.21436` rating periods/day is tuned so that an inactive
player's RD grows from 60 → 110 over one full year.

### Source references
- [lichess-org/lila](https://github.com/lichess-org/lila): `modules/rating/src/main/glicko2/RatingCalculator.scala`
- [niklasf's explanation](https://github.com/lichess-org/lila/discussions/13738)
- [Glicko-2 paper](http://www.glicko.net/glicko/glicko2.pdf) (Glickman, 2012)

---

## Installation

```bash
go get github.com/Tibz-Dankan/glicko2
```

**Requirements:** Go 1.18+. Zero external dependencies.

---

## Quick start

```go
package main

import (
    "fmt"
    "github.com/Tibz-Dankan/glicko2"
)

func main() {
    // New user — starts at 1500 ± 500
    player := glicko2.NewRating()

    // Puzzle imported from the Lichess CSV database
    puzzle := glicko2.NewPuzzleRating(1760, 80)

    // Player solved the puzzle. Last played 2 days ago.
    newPlayer, newPuzzle := glicko2.ComputeGame(player, puzzle, true, 2.0)

    fmt.Printf("Player: %.0f ± %.0f  (was %.0f ± %.0f)\n",
        newPlayer.Rating, newPlayer.Deviation,
        player.Rating, player.Deviation)

    fmt.Printf("Puzzle: %.0f ± %.0f  (was %.0f ± %.0f)\n",
        newPuzzle.Rating, newPuzzle.Deviation,
        puzzle.Rating, puzzle.Deviation)

    fmt.Printf("Rating diff: %+d\n", glicko2.RatingDiff(player, newPlayer))
}
```

---

## API

### Types

```go
// Rating holds the three Glicko-2 components. All three must be persisted.
type Rating struct {
    Rating     float64  // Elo-scale rating, e.g. 1500
    Deviation  float64  // Rating Deviation (RD), e.g. 350. Lower = more stable.
    Volatility float64  // Expected fluctuation σ, typically 0.06–0.09
}
```

### Constructors

```go
// NewRating returns a Rating with Lichess default values (1500 / 500 / 0.09).
// Use for every new user account.
func NewRating() Rating

// NewPuzzleRating returns a Rating for a puzzle with a known rating and
// deviation (e.g. from the Lichess CSV database). Volatility = default.
func NewPuzzleRating(rating, deviation float64) Rating
```

### Core function

```go
// ComputeGame returns updated ratings for both the player and the puzzle
// after a single puzzle attempt.
//
//   player           — loaded from user_puzzle_ratings
//   puzzle           — loaded from the puzzles table
//   win              — true if the player solved correctly
//   daysSinceLastGame — 0.0 if this is their first puzzle
func ComputeGame(player, puzzle Rating, win bool, daysSinceLastGame float64) (newPlayer, newPuzzle Rating)
```

### Helpers

```go
// RatingDiff returns the integer rating change between before and after.
// Useful for displaying "+12" or "-8" to users.
func RatingDiff(before, after Rating) int

// IsProvisional reports whether RD > 110 (fewer than ~20 games played).
func (r Rating) IsProvisional() bool

// ConfidenceInterval returns the 95% confidence band [low, high].
func (r Rating) ConfidenceInterval() (low, high float64)
```

### Constants

| Constant | Value | Meaning |
|---|---|---|
| `DefaultRating` | 1500 | Starting rating |
| `DefaultDeviation` | 500 | Starting RD (new users) |
| `DefaultVolatility` | 0.09 | Starting σ |
| `RatingPeriodsPerDay` | 0.21436 | Lichess fractional period constant |
| `MinRating` / `MaxRating` | 600 / 4000 | Sanity clamps |
| `MinDeviation` / `MaxDeviation` | 45 / 500 | Sanity clamps |

---

## Database schema (BiTE / PostgreSQL)

You must persist all three rating components between games.
The volatility column is the one most often forgotten.

```sql
-- Users table extension
ALTER TABLE user_puzzle_ratings
    ADD COLUMN IF NOT EXISTS rating          INTEGER NOT NULL DEFAULT 1500,
    ADD COLUMN IF NOT EXISTS rating_deviation INTEGER NOT NULL DEFAULT 500,
    ADD COLUMN IF NOT EXISTS volatility      FLOAT   NOT NULL DEFAULT 0.09,
    ADD COLUMN IF NOT EXISTS last_played_at  TIMESTAMPTZ;

-- Puzzles table extension
ALTER TABLE puzzles
    ADD COLUMN IF NOT EXISTS volatility FLOAT NOT NULL DEFAULT 0.09;
```

---

## Integration example (Go/Fiber)

```go
import (
    "time"
    "github.com/Tibz-Dankan/glicko2"
)

func CompletePuzzle(c *fiber.Ctx) error {
    // 1. Load current ratings from database
    userRow, _ := db.GetUserPuzzleRating(userID)
    puzzle, _  := db.GetPuzzle(puzzleID)

    player := glicko2.Rating{
        Rating:     float64(userRow.Rating),
        Deviation:  float64(userRow.RatingDeviation),
        Volatility: userRow.Volatility,
    }
    puzzleRating := glicko2.Rating{
        Rating:     float64(puzzle.Rating),
        Deviation:  float64(puzzle.RatingDeviation),
        Volatility: puzzle.Volatility,
    }

    // 2. Calculate days since last puzzle
    daysSince := 0.0
    if userRow.LastPlayedAt != nil {
        daysSince = time.Since(*userRow.LastPlayedAt).Hours() / 24.0
    }

    // 3. Compute new ratings
    newPlayer, newPuzzle := glicko2.ComputeGame(
        player, puzzleRating, requestBody.Win, daysSince,
    )

    // 4. Persist
    db.UpdateUserPuzzleRating(userID, newPlayer)
    db.UpdatePuzzleRating(puzzleID, newPuzzle)

    // 5. Return diff to frontend
    return c.JSON(fiber.Map{
        "ratingDiff": glicko2.RatingDiff(player, newPlayer),
        "newRating":  int(newPlayer.Rating),
    })
}
```

---

## Running tests

```bash
go test ./...
go test -v ./...        # verbose output
go test -run TestComputeGame_Win_RatingDirection
```

---

## Lichess constants explained

| Constant | Value | Why |
|---|---|---|
| τ (tau) | 0.75 | Constrains volatility change per game. Lower = more stable σ. |
| RD min | 45 | Floors RD so even established ratings can still change. |
| σ default | 0.09 | Slightly above paper's 0.06 — new players adjust faster. |
| RD start | 500 | High uncertainty forces large early swings toward true strength. |
| Periods/day | 0.21436 | RD grows from 60 → 110 over one year of inactivity. |

---

## License

MIT. See [LICENSE](LICENSE).

The Glicko-2 algorithm itself is in the public domain (Glickman, 2012).
