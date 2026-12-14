package store

import (
	"strings"
	"testing"
)

func TestBagPackUnpack(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	cellar := mk(t, s, KindPlace, "Cellar", &home.ID, nil)
	shelf := mk(t, s, KindBox, "Shelf box", &cellar.ID, nil)
	ties := mk(t, s, KindItem, "Cable tie", &shelf.ID, func(e *Entry) { e.Quantity = ptr(6) })
	mixer := mk(t, s, KindItem, "Mixer", &cellar.ID, nil)
	psu := mk(t, s, KindItem, "Mixer PSU", &cellar.ID, nil)
	if _, err := s.Attach(psu.ID, mixer.ID, "t"); err != nil {
		t.Fatal(err)
	}
	cables := mk(t, s, KindBox, "Cable box", &cellar.ID, nil)
	mk(t, s, KindItem, "XLR cable", &cables.ID, nil)

	if st, _ := s.Bag(); st.ID != 0 || st.Open {
		t.Fatalf("no bag before first use: %+v", st)
	}
	st, err := s.BagStart(UseRequest{Project: "Festival"}, "t")
	if err != nil || st.ID == 0 || !st.Open || st.Project != "Festival" {
		t.Fatalf("start: %+v %v", st, err)
	}
	// the bag is no site in the list, no place to pick, and Move refuses it
	sites, _ := s.Children(nil)
	if len(sites) != 1 {
		t.Fatalf("sites = %+v", sites)
	}
	locs, _ := s.Locations(0)
	for _, l := range locs {
		if l.ID == st.ID {
			t.Fatal("bag offered as a place")
		}
	}
	if _, err := s.Move(mixer.ID, st.ID, "t"); err == nil {
		t.Fatal("plain move into the bag")
	}

	// 2 of 6 cable ties, the mixer (its PSU comes along), a whole box
	r, err := s.BagAdd(ties.ID, ptr(2), "t")
	if err != nil || r.Entry.ID == ties.ID || *r.Entry.Quantity != 2 {
		t.Fatalf("partial add: %+v %v", r, err)
	}
	if e, _ := s.Get(ties.ID); *e.Quantity != 4 {
		t.Fatal("source not reduced")
	}
	if _, err := s.BagAdd(mixer.ID, nil, "t"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Get(psu.ID); *e.ParentID != st.ID || !e.Attached {
		t.Fatal("accessory did not come along")
	}
	if _, err := s.BagAdd(cables.ID, nil, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BagAdd(cables.ID, nil, "t"); err == nil {
		t.Fatal("added twice")
	}
	st, _ = s.Bag()
	if len(st.Items) != 4 { // ties, mixer, PSU (attached), cable box
		t.Fatalf("bag items = %d", len(st.Items))
	}
	for _, it := range st.Items {
		if it.Name == "Cable tie" && (it.FromID != shelf.ID || len(it.From) != 3) {
			t.Fatalf("origin of ties: %+v", it)
		}
	}
	f, _ := s.GetFull(mixer.ID)
	if !f.InBag || len(f.BagFrom) == 0 || f.BagFrom[len(f.BagFrom)-1].ID != cellar.ID {
		t.Fatalf("entry bag info: %v %+v", f.InBag, f.BagFrom)
	}
	// suggestions never propose the bag
	sug, _ := s.Suggest("Mixer", "", nil, 8)
	for _, x := range sug {
		if x.ID == st.ID {
			t.Fatal("bag suggested")
		}
	}

	// put the cable box back, then unpack the rest to a new place for the packing project
	stage := mk(t, s, KindPlace, "Stage left", &home.ID, nil)
	ret, err := s.BagReturn([]int64{cables.ID}, "t")
	if err != nil || len(ret.Done) != 1 || ret.Closed {
		t.Fatalf("return: %+v %v", ret, err)
	}
	if e, _ := s.Get(cables.ID); *e.ParentID != cellar.ID {
		t.Fatal("box not back")
	}
	un, err := s.BagUnpack(BagUnpackRequest{To: stage.ID}, "t")
	if err != nil || !un.Closed || un.Project != "Festival" || len(un.Done) != 2 {
		t.Fatalf("unpack: %+v %v", un, err)
	}
	if !strings.Contains(strings.Join(un.Used, ","), "Mixer") || !strings.Contains(strings.Join(un.Used, ","), "Cable tie") {
		t.Fatalf("used = %v", un.Used)
	}
	if e, _ := s.Get(psu.ID); *e.ParentID != stage.ID || !e.Attached || !e.InUse {
		t.Fatalf("accessory after unpack: %+v", e)
	}
	if st, _ = s.Bag(); st.Open || len(st.Items) != 0 || st.ProjectID != nil {
		t.Fatalf("bag after unpack: %+v", st)
	}
}

func TestBagReturnMergesAndReattaches(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	other := mk(t, s, KindPlace, "Other", &home.ID, nil)
	ties := mk(t, s, KindItem, "Cable tie", &room.ID, func(e *Entry) { e.Quantity = ptr(10) })
	printer := mk(t, s, KindItem, "Printer", &room.ID, nil)
	cable := mk(t, s, KindItem, "USB cable", &room.ID, nil)
	s.Attach(cable.ID, printer.ID, "t")
	busy := mk(t, s, KindItem, "Drill", &room.ID, nil)
	s.StartUse(busy.ID, UseRequest{Project: "Shelf"}, "t")

	part, _ := s.BagAdd(ties.ID, ptr(3), "t")
	if _, err := s.BagAdd(ties.ID, ptr(2), "t"); err != nil { // joins the pieces already in the bag
		t.Fatal(err)
	}
	if e, _ := s.Get(part.Entry.ID); *e.Quantity != 5 {
		t.Fatalf("pieces in the bag = %d", *e.Quantity)
	}
	if _, err := s.BagAdd(cable.ID, nil, "t"); err != nil { // just the accessory: taken out, still belongs to the printer
		t.Fatal(err)
	}
	if e, _ := s.Get(cable.ID); e.Attached || e.GoesWith == nil {
		t.Fatalf("accessory in the bag: %+v", e)
	}
	r, err := s.BagAdd(busy.ID, nil, "t")
	if err != nil || r.Note == "" {
		t.Fatalf("busy add: %+v %v", r, err)
	}
	// unpacking with a project leaves the drill in its old use
	un, err := s.BagUnpack(BagUnpackRequest{IDs: []int64{busy.ID}, To: other.ID, Project: "Festival"}, "t")
	if err != nil || len(un.Done) != 1 || len(un.Used) != 0 || len(un.Skipped) != 1 {
		t.Fatalf("unpack busy: %+v %v", un, err)
	}
	// everything else back: ties merge into the old entry, the cable goes back onto the printer
	ret, err := s.BagReturn(nil, "t")
	if err != nil || len(ret.Done) != 2 || !ret.Closed {
		t.Fatalf("return all: %+v %v", ret, err)
	}
	if e, _ := s.Get(ties.ID); *e.Quantity != 10 {
		t.Fatalf("ties back = %d", *e.Quantity)
	}
	if _, err := s.Get(part.Entry.ID); err == nil {
		t.Fatal("bag entry of the ties still there")
	}
	if e, _ := s.Get(cable.ID); !e.Attached || *e.ParentID != room.ID {
		t.Fatalf("cable not back on the printer: %+v", e)
	}
	if err := s.BagClose(); err != nil {
		t.Fatal(err)
	}
}

func TestBagCloseNeedsEmpty(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	x := mk(t, s, KindItem, "Lamp", &room.ID, nil)
	s.BagAdd(x.ID, nil, "t")
	if err := s.BagClose(); err == nil {
		t.Fatal("closed with things inside")
	}
	if _, err := s.BagUnpack(BagUnpackRequest{To: room.ID, NoProject: true}, "t"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Get(x.ID); e.InUse {
		t.Fatal("marked in use without a project")
	}
	if _, err := s.BagAdd(room.ID, nil, "t"); err == nil {
		t.Fatal("a place in the bag")
	}
}
