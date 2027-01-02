package ui

import "testing"

func TestDotMarqueeScrollsEvenWhenFits(t *testing.T) {
	s := newDotMarqueeState(20)
	if got := dotMarqueeCycle(40, 100); got != 140 {
		t.Fatalf("dotMarqueeCycle(40, 100) = %d, want 140", got)
	}

	// Still inactive when text or panel is empty.
	if active, _ := s.advance(0.1, 0, 60); active {
		t.Fatal("expected inactive when text is empty")
	}

	// Short text that fits inside the panel still scrolls across and wraps cleanly.
	wrapped := false
	for range 120 {
		prev := s.col
		active, _ := s.advance(0.1, 40, 100)
		if !active {
			t.Fatal("expected active even when text fits")
		}
		if prev > 0 && s.col == 0 {
			wrapped = true
			break
		}
	}
	if !wrapped {
		t.Fatal("short text did not complete full panel scroll cycle")
	}
}

func TestDotMarqueeHoldStepAndWrap(t *testing.T) {
	s := newDotMarqueeState(20)

	// Hold phase keeps column at 0.
	for range 10 {
		active, moved := s.advance(0.1, 80, 40)
		if !active || moved || s.col != 0 {
			t.Fatalf("expected hold at 0, got active=%v moved=%v col=%d", active, moved, s.col)
		}
	}

	// Finish hold and verify discrete column stepping begins.
	for range 8 {
		s.advance(0.1, 80, 40)
	}
	if s.col <= 0 {
		t.Fatalf("expected scrolling after hold, got col=%d", s.col)
	}

	// Advance through full cycle and verify clean wrap back to 0 + hold reset.
	wrapped := false
	for range 120 {
		prev := s.col
		active, _ := s.advance(0.1, 80, 40)
		if !active {
			t.Fatal("expected active while overflowing")
		}
		if prev > 0 && s.col == 0 {
			wrapped = true
			if s.holdRemaining <= 0 {
				t.Fatalf("expected hold reset after wrap, got holdRemaining=%v", s.holdRemaining)
			}
			break
		}
	}
	if !wrapped {
		t.Fatal("dot marquee did not wrap after full cycle")
	}
}

func TestBuildDotMatrixGrid(t *testing.T) {
	g := buildDotMatrixGrid("HI", 7, nil)
	// 'H' (5) + 1 kerning + 'I' (3) = 9 cols.
	if g.rows != 7 || g.cols != 9 {
		t.Fatalf("grid dims = %dx%d, want 9x7", g.cols, g.rows)
	}
	// Top-left of 'H' is lit; kerning column 5 is blank.
	if !g.at(0, 0) {
		t.Error("expected H top-left dot to be lit")
	}
	for r := range 7 {
		if g.at(5, r) {
			t.Errorf("expected kerning column 5 row %d to be dark", r)
		}
	}
}

func TestTextMarqueeScrollsAndWraps(t *testing.T) {
	s := newTextMarqueeState(40)
	if got := textMarqueeCycle(80, 200); got != 280 {
		t.Fatalf("textMarqueeCycle(80, 200) = %v, want 280", got)
	}
	if active, _ := s.advance(0.1, 0, 200); active {
		t.Fatal("expected inactive when text width is 0")
	}

	wrapped := false
	for range 120 {
		prev := s.offset
		active, _ := s.advance(0.1, 80, 200)
		if !active {
			t.Fatal("expected active even when text fits")
		}
		if prev > 0 && s.offset == 0 {
			wrapped = true
			if s.holdRemaining <= 0 {
				t.Fatalf("expected hold reset after wrap, got holdRemaining=%v", s.holdRemaining)
			}
			break
		}
	}
	if !wrapped {
		t.Fatal("text marquee did not wrap after full cycle")
	}
}
