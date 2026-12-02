package api

import (
	"reflect"
	"testing"

	rcmv1 "github.com/dusansimic/rc59-manager/backend/internal/gen/rcm/v1"
)

func names(h []GenHost) []string {
	out := make([]string, len(h))
	for i, x := range h {
		out[i] = x.Hostname
	}
	return out
}

func TestPlanSequence(t *testing.T) {
	got, err := PlanSequence(&rcmv1.SequenceSpec{Prefix: "rc1", From: 1, To: 4, Pad: 2}, map[string]bool{"rc102": true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"rc101", "rc102", "rc103", "rc104"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("names = %v, want %v", names(got), want)
	}
	for _, h := range got {
		if h.Row != nil || h.Col != nil {
			t.Errorf("%s must not be placed", h.Hostname)
		}
		if h.Exists != (h.Hostname == "rc102") {
			t.Errorf("%s exists = %v", h.Hostname, h.Exists)
		}
	}
	got, _ = PlanSequence(&rcmv1.SequenceSpec{Prefix: "pc", From: 9, To: 11, Pad: 0}, nil)
	if want := []string{"pc9", "pc10", "pc11"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("no pad: %v", names(got))
	}
	got, _ = PlanSequence(&rcmv1.SequenceSpec{Prefix: "x", From: 7, To: 7, Pad: 3}, nil)
	if got[0].Hostname != "x007" {
		t.Errorf("pad 3: %v", names(got))
	}
}

func TestPlanSequenceErrors(t *testing.T) {
	cases := map[string]*rcmv1.SequenceSpec{
		"to<from":      {Prefix: "a", From: 5, To: 1},
		"negative":     {Prefix: "a", From: -1, To: 1},
		"too many":     {Prefix: "a", From: 0, To: 5000},
		"bad pad":      {Prefix: "a", From: 1, To: 2, Pad: 10},
		"bad hostname": {Prefix: "-a", From: 1, To: 2},
		"bad chars":    {Prefix: "a b", From: 1, To: 2},
		"empty prefix": {Prefix: "", From: 1, To: 1, Pad: 0}, // "1" is valid, so no error expected below
	}
	for name, sp := range cases {
		_, err := PlanSequence(sp, nil)
		if name == "empty prefix" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if _, err := PlanSequence(nil, nil); err == nil {
		t.Error("nil spec must fail")
	}
}

func TestPlanRowCol(t *testing.T) {
	got, err := PlanRowCol(&rcmv1.RowColSpec{Prefix: "rc1", RowFrom: 1, RowTo: 2, ColFrom: 1, ColTo: 3}, map[string]bool{"rc112": true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"rc111", "rc112", "rc113", "rc121", "rc122", "rc123"}; !reflect.DeepEqual(names(got), want) {
		t.Fatalf("names = %v", names(got))
	}
	for _, h := range got {
		switch h.Hostname {
		case "rc112":
			if !h.Exists || h.Row != nil {
				t.Errorf("existing host must be skipped and not placed: %+v", h)
			}
		case "rc123":
			if h.Row == nil || *h.Row != 1 || *h.Col != 2 {
				t.Errorf("rc123 cell = %v,%v want 1,2", h.Row, h.Col)
			}
		case "rc111":
			if *h.Row != 0 || *h.Col != 0 {
				t.Errorf("rc111 must be at 0,0")
			}
		}
	}
	rows, cols := GridFor(got, 1, 1)
	if rows != 2 || cols != 3 {
		t.Errorf("grid = %dx%d, want 2x3", rows, cols)
	}
	rows, cols = GridFor(got, 6, 6)
	if rows != 6 || cols != 6 {
		t.Errorf("grid must not shrink: %dx%d", rows, cols)
	}
}

func TestPlanRowColOccupied(t *testing.T) {
	got, err := PlanRowCol(&rcmv1.RowColSpec{Prefix: "rc", RowFrom: 0, RowTo: 0, ColFrom: 0, ColTo: 1}, nil, map[Cell]bool{{0, 1}: true})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Row == nil {
		t.Error("rc00 must be placed")
	}
	if got[1].Row != nil || got[1].Exists {
		t.Errorf("rc01 must stay unplaced (cell taken): %+v", got[1])
	}
}

func TestPlanRowColErrors(t *testing.T) {
	bad := []*rcmv1.RowColSpec{
		{Prefix: "a", RowFrom: 3, RowTo: 1, ColFrom: 0, ColTo: 1},
		{Prefix: "a", RowFrom: 0, RowTo: 10, ColFrom: 0, ColTo: 1},
		{Prefix: "a", RowFrom: 0, RowTo: 1, ColFrom: -1, ColTo: 1},
		{Prefix: "_", RowFrom: 0, RowTo: 1, ColFrom: 0, ColTo: 1},
	}
	for i, sp := range bad {
		if _, err := PlanRowCol(sp, nil, nil); err == nil {
			t.Errorf("case %d: want error", i)
		}
	}
}
