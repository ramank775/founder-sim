package game

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ramank775/founder-sim/internal/store"
)

// The whiteboard's own limits (docs/GAME_SCREEN.md §7.4): "at most 50 lines
// of 140 characters".
const (
	maxBoardItems = 50
	maxBoardChars = 140
)

var (
	ErrNoSuchBoardItem = errors.New("no such whiteboard item")
	ErrBoardFull       = errors.New("the whiteboard is full")
	ErrBoardBadText    = errors.New("that line is too long or empty")
)

// nextBoardID is one past the highest numeric id already on the board:
// "w"+(len+1) reused a still-live id once a remove had shrunk the slice
// (add A w1, add B w2, remove w1, add C w2 again — ticking or removing "C"
// then hit "B" instead), so a fresh id must survive removals, not just count
// what remains (finding, milestone 2 review).
func nextBoardID(items []store.BoardItem) string {
	max := 0
	for _, it := range items {
		var n int
		if _, err := fmt.Sscanf(it.ID, "w%d", &n); err == nil && n > max {
			max = n
		}
	}
	return fmt.Sprintf("w%d", max+1)
}

func findBoardIndex(rec *store.RunRecord, id string) int {
	for i, it := range rec.Board {
		if it.ID == id {
			return i
		}
	}
	return -1
}

func clipText(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len([]rune(s)) > maxBoardChars {
		return "", false
	}
	return s, true
}

// applyBoardOp is Service.Board's pure mutation, split out so it's easy to
// test op by op (docs/GAME_SCREEN.md §13's `board` route).
func applyBoardOp(rec *store.RunRecord, op, id, text, src, to string) error {
	switch op {
	case "add":
		clean, ok := clipText(text)
		if !ok {
			return ErrBoardBadText
		}
		if len(rec.Board) >= maxBoardItems {
			return ErrBoardFull
		}
		rec.Board = append(rec.Board, store.BoardItem{ID: nextBoardID(rec.Board), Text: clean, Src: src})
		return nil
	case "edit":
		i := findBoardIndex(rec, id)
		if i < 0 {
			return ErrNoSuchBoardItem
		}
		clean, ok := clipText(text)
		if !ok {
			return ErrBoardBadText
		}
		rec.Board[i].Text = clean
		return nil
	case "tick", "untick":
		i := findBoardIndex(rec, id)
		if i < 0 {
			return ErrNoSuchBoardItem
		}
		rec.Board[i].Done = op == "tick"
		return nil
	case "remove":
		i := findBoardIndex(rec, id)
		if i < 0 {
			return ErrNoSuchBoardItem
		}
		rec.Board = append(rec.Board[:i], rec.Board[i+1:]...)
		return nil
	case "move":
		return moveBoardItem(rec, id, to)
	case "wipe":
		rec.Board = nil
		return nil
	default:
		return fmt.Errorf("unknown board op %q", op)
	}
}

// moveBoardItem reorders id to sit just before to, or to the end if to is ""
// or unknown.
func moveBoardItem(rec *store.RunRecord, id, to string) error {
	i := findBoardIndex(rec, id)
	if i < 0 {
		return ErrNoSuchBoardItem
	}
	item := rec.Board[i]
	rec.Board = append(rec.Board[:i], rec.Board[i+1:]...)
	j := findBoardIndex(rec, to)
	if j < 0 {
		rec.Board = append(rec.Board, item)
		return nil
	}
	rec.Board = append(rec.Board[:j], append([]store.BoardItem{item}, rec.Board[j:]...)...)
	return nil
}
