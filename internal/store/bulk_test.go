package store

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func tinyPNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	return b.Bytes()
}

func TestBulkStock(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	box := mk(t, s, KindBox, "Cinch box", nil, func(e *Entry) { p := mk(t, s, KindPlace, "Room", &home.ID, nil); e.ParentID = &p.ID })
	cinch := mk(t, s, KindItem, "Cinch cable", &box.ID, func(e *Entry) { e.Bulk = true; e.Quantity = ptr(7) })
	if !cinch.Bulk || cinch.Quantity != nil {
		t.Fatalf("created %+v", cinch)
	}
	// never tracked piece by piece
	if _, err := s.StartUse(cinch.ID, UseRequest{Project: "Gig"}, "t"); err == nil {
		t.Fatal("in use")
	}
	if _, err := s.Lend(cinch.ID, LendRequest{Holder: "Max"}, "t"); err == nil {
		t.Fatal("lent")
	}
	if _, err := s.BagAdd(cinch.ID, nil, "t"); err == nil {
		t.Fatal("into the bag")
	}
	if _, err := s.AdjustQuantity(cinch.ID, 1, "t"); err == nil {
		t.Fatal("counted up")
	}
	dev := mk(t, s, KindItem, "Amp", &box.ID, nil)
	if _, err := s.Attach(cinch.ID, dev.ID, "t"); err == nil {
		t.Fatal("stock as an accessory")
	}
	// lists show it
	kids, _ := s.Children(&box.ID)
	found := false
	for _, k := range kids {
		found = found || (k.ID == cinch.ID && k.Bulk)
	}
	if !found {
		t.Fatal("bulk flag missing in lists")
	}
	// back and forth: a number ends "many", bulk=true ends the number
	e, err := s.Update(cinch.ID, Patch{Quantity: ptr(3)}, "t")
	if err != nil || e.Bulk || *e.Quantity != 3 {
		t.Fatalf("to counted: %+v %v", e, err)
	}
	yes := true
	e, err = s.Update(cinch.ID, Patch{Bulk: &yes}, "t")
	if err != nil || !e.Bulk || e.Quantity != nil {
		t.Fatalf("to many: %+v %v", e, err)
	}
	// something in use cannot become stock
	s.StartUse(dev.ID, UseRequest{Project: "Gig"}, "t")
	if _, err := s.Update(dev.ID, Patch{Bulk: &yes}, "t"); err == nil {
		t.Fatal("busy item became stock")
	}
}

func TestMergeEntry(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	red := mk(t, s, KindItem, "Cinch cable (red)", &room.ID, func(e *Entry) { e.Quantity = ptr(2); e.Code = "C-1"; e.Notes = "red ones" })
	yellow := mk(t, s, KindItem, "Cinch cable (yellow)", &room.ID, func(e *Entry) { e.Quantity = ptr(3) })
	if err := s.AddAlias(red.ID, "4006381333931", "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddPhoto(red.ID, tinyPNG(), "t"); err != nil {
		t.Fatal(err)
	}
	r, err := s.MergeEntry(red.ID, yellow.ID, true, "t")
	if err != nil || r.Photos != 1 || r.Codes != 2 || r.TypeDeleted != "Cinch cable (red)" || *r.Into.Quantity != 5 {
		t.Fatalf("merge: %+v %v", r, err)
	}
	if id, _ := s.ByCode("C-1"); id != yellow.ID {
		t.Fatal("old code does not lead to the merged entry")
	}
	if id, _ := s.ByCode("4006381333931"); id != yellow.ID {
		t.Fatal("extra code not moved")
	}
	if _, err := s.Get(red.ID); err == nil {
		t.Fatal("source still there")
	}
	if e, _ := s.Get(yellow.ID); e.Notes != "red ones" {
		t.Fatalf("notes %q", e.Notes)
	}
	// into loose stock: stays "many"
	stock := mk(t, s, KindItem, "Cinch cable", &room.ID, func(e *Entry) { e.Bulk = true })
	r, err = s.MergeEntry(yellow.ID, stock.ID, true, "t")
	if err != nil || !r.Into.Bulk || r.Into.Quantity != nil {
		t.Fatalf("into stock: %+v %v", r, err)
	}
	// busy things don't merge
	amp := mk(t, s, KindItem, "Amp", &room.ID, nil)
	s.StartUse(amp.ID, UseRequest{Project: "Gig"}, "t")
	if _, err := s.MergeEntry(amp.ID, stock.ID, true, "t"); err == nil {
		t.Fatal("merged something in use")
	}
}
