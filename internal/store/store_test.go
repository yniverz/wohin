package store

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(Config{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func mk(t *testing.T, s *Store, kind, name string, parent *int64, mod func(*Entry)) Entry {
	t.Helper()
	e := Entry{Kind: kind, Name: name, ParentID: parent}
	if mod != nil {
		mod(&e)
	}
	got, err := s.Create(NewEntry{Entry: e}, "test")
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return got
}

func ptr(v int64) *int64 { return &v }

func TestTreeCodesSearch(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	cellar := mk(t, s, KindPlace, "Cellar", &home.ID, func(e *Entry) { e.Description = "electronics and tools" })
	shelf := mk(t, s, KindBox, "Shelf 2", &cellar.ID, func(e *Entry) { e.Code = "S2" }) // a shelf is a box: places sit only in sites
	box := mk(t, s, KindBox, "Cables", &shelf.ID, nil)
	if box.Code != "W-0001" {
		t.Fatalf("auto code = %q", box.Code)
	}
	box2 := mk(t, s, KindBox, "Old box", &shelf.ID, func(e *Entry) { e.Code = "12" })
	if _, err := s.Create(NewEntry{Entry: Entry{Kind: KindBox, Name: "dup", ParentID: &shelf.ID, Code: " 12 "}}, ""); err == nil {
		t.Fatal("duplicate code accepted")
	}
	cable := mk(t, s, KindItem, "USB-C Ladekabel", &box.ID, func(e *Entry) {
		e.Category = "Kabel"
		e.Tags = []string{"usb", "#USB", " usb-c "}
		e.Quantity = ptr(3)
	})
	if len(cable.Tags) != 2 {
		t.Fatalf("tags = %v", cable.Tags)
	}
	mk(t, s, KindItem, "HDMI Adapter", &box2.ID, func(e *Entry) { e.Category = "Adapter" })

	// place inside box refused
	if _, err := s.Create(NewEntry{Entry: Entry{Kind: KindPlace, Name: "x", ParentID: &box.ID}}, ""); err == nil {
		t.Fatal("place in box accepted")
	}

	for q, want := range map[string]string{
		"kabel":   "USB-C Ladekabel", // substring of compound word
		"ladekab": "USB-C Ladekabel",
		"adaptr":  "HDMI Adapter",    // typo → fuzzy
		"kabl":    "USB-C Ladekabel", // typo inside a compound word
		"hdni":    "HDMI Adapter",
		"12":      "Old box",      // code
		"w-0001":  "Cables",       // code, case-insensitive
		"hdmi ad": "HDMI Adapter", // short term filters
	} {
		hits, err := s.Search(q, "", 10)
		if err != nil {
			t.Fatal(q, err)
		}
		if len(hits) == 0 || hits[0].Name != want {
			t.Errorf("search %q: got %+v, want first %q", q, hits, want)
		}
	}
	if hits, _ := s.Search("kabl", "", 10); len(hits) != 1 {
		t.Errorf("kabl should only find the cable: %+v", hits)
	}
	mk(t, s, KindSite, "Karlsbad", nil, nil)
	if hits, _ := s.Search("kabl", "", 10); len(hits) != 1 {
		t.Errorf("kabl must not find Karlsbad: %+v", hits)
	}
	hits, _ := s.Search("kabel", "", 10)
	if len(hits[0].Path) != 4 || hits[0].Path[3].Name != "Cables" {
		t.Errorf("path = %+v", hits[0].Path)
	}

	// move the box with its content into the other box? box in box is fine
	if _, err := s.Move(box.ID, box2.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move(box2.ID, cable.ID, "test"); err == nil {
		t.Fatal("cycle accepted")
	}
	p, _ := s.Path(cable.ID)
	if p[len(p)-1].Name != "Cables" || p[len(p)-2].Name != "Old box" {
		t.Errorf("path after move = %+v", p)
	}

	// alias
	if err := s.AddAlias(box2.ID, "4006381333931", "test"); err != nil {
		t.Fatal(err)
	}
	if id, err := s.ByCode("4006381333931"); err != nil || id != box2.ID {
		t.Fatalf("alias lookup %d %v", id, err)
	}
	if err := s.AddAlias(box.ID, "12", "test"); err == nil {
		t.Fatal("alias equal to another code accepted")
	}

	// quantity + history
	if e, err := s.AdjustQuantity(cable.ID, -1, "test"); err != nil || *e.Quantity != 2 {
		t.Fatalf("adjust: %v %v", e.Quantity, err)
	}
	h, _ := s.History(cable.ID, 10)
	if len(h) < 2 || h[0].Action != "quantity" {
		t.Errorf("history = %+v", h)
	}

	// suggest: a new USB cable belongs where the cables are
	sg, err := s.Suggest("USB Kabel", "Kabel", []string{"usb"}, 5)
	if err != nil || len(sg) == 0 || sg[0].ID != box.ID {
		t.Fatalf("suggest = %+v %v", sg, err)
	}

	// delete refuses non-empty
	if _, err := s.Delete(box.ID, "test"); err == nil {
		t.Fatal("deleted non-empty box")
	}
	if _, err := s.Delete(cable.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(cable.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("still there")
	}
	if hits, _ := s.Search("ladekabel", "", 10); len(hits) != 0 {
		t.Errorf("deleted entry still found: %+v", hits)
	}

	// update code: free text, then alias promoted to main code
	if _, err := s.Update(box2.ID, Patch{Code: strPtr("4006381333931")}, "t"); err != nil {
		t.Fatal(err)
	}
	if al, _ := s.Aliases(box2.ID); len(al) != 0 {
		t.Errorf("alias not removed after promotion: %+v", al)
	}
	locs, _ := s.Locations(home.ID)
	if len(locs) != 5 {
		t.Errorf("locations = %d", len(locs))
	}
}

func strPtr(s string) *string { return &s }

func TestNaturalLess(t *testing.T) {
	if !naturalLess("Regal 2", "Regal 10") || naturalLess("Regal 10", "Regal 2") || !naturalLess("a", "B") {
		t.Fatal("natural order wrong")
	}
}

func TestPhotoOrientation(t *testing.T) {
	s := open(t)
	site := mk(t, s, KindSite, "Home", nil, nil)
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for x := 0; x < 400; x++ {
		for y := 0; y < 200; y++ {
			img.Set(x, y, color.RGBA{uint8(x), 0, 0, 255})
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	data := withOrientation(buf.Bytes(), 6)
	if o := jpegOrientation(data); o != 6 {
		t.Fatalf("orientation = %d", o)
	}
	p, err := s.AddPhoto(site.ID, data, "t")
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 200 || p.Height != 400 {
		t.Fatalf("not rotated: %dx%d", p.Width, p.Height)
	}
	if _, err := s.AddPhoto(site.ID, []byte("nope"), "t"); err == nil {
		t.Fatal("garbage accepted")
	}
}

// withOrientation inserts an EXIF APP1 segment with the given orientation after SOI.
func withOrientation(j []byte, o uint16) []byte {
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, byte(o >> 8), byte(o), 0, 0, 0, 0, 0, 0, 0, 0}
	seg := append([]byte("Exif\x00\x00"), tiff...)
	l := len(seg) + 2
	app1 := append([]byte{0xFF, 0xE1, byte(l >> 8), byte(l)}, seg...)
	out := append([]byte{}, j[:2]...)
	out = append(out, app1...)
	return append(out, j[2:]...)
}

func TestNestingRules(t *testing.T) {
	s := open(t)
	site := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Room", &site.ID, nil)
	box := mk(t, s, KindBox, "Box", &room.ID, nil)
	inner := mk(t, s, KindBox, "Inner box", &box.ID, nil)
	item := mk(t, s, KindItem, "Thing", &inner.ID, nil)
	for _, c := range []struct {
		kind   string
		parent int64
	}{{KindItem, site.ID}, {KindBox, site.ID}, {KindItem, item.ID}, {KindBox, item.ID}, {KindPlace, box.ID}, {KindPlace, item.ID}, {KindPlace, room.ID}} {
		p := c.parent
		if _, err := s.Create(NewEntry{Entry: Entry{Kind: c.kind, Name: "x", ParentID: &p}}, ""); err == nil {
			t.Errorf("%s inside entry %d accepted", c.kind, c.parent)
		}
	}
	if _, err := s.Move(box.ID, site.ID, ""); err == nil {
		t.Error("box moved directly into a site")
	}
	if _, err := s.Move(item.ID, room.ID, ""); err != nil {
		t.Errorf("item into place refused: %v", err)
	}
	k := KindItem
	if _, err := s.Update(box.ID, Patch{Kind: &k}, ""); err == nil {
		t.Error("box with content became an item")
	}
	pk := KindPlace
	if _, err := s.Update(inner.ID, Patch{Kind: &pk}, ""); err == nil {
		t.Error("box inside a box became a place")
	}
	bk := KindBox
	if _, err := s.Update(room.ID, Patch{Kind: &bk}, ""); err == nil {
		t.Error("place directly in a site became a box")
	}
}

func TestAPITokenExpiry(t *testing.T) {
	s := open(t)
	tk, secret, err := s.CreateAPIToken("agent", ScopeRead, 1, "t")
	if err != nil || tk.Expires == 0 {
		t.Fatal(err, tk)
	}
	if _, err := s.CheckAPIToken(secret); err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Now().Add(49 * time.Hour) }
	if _, err := s.CheckAPIToken(secret); err == nil {
		t.Fatal("expired token accepted")
	}
}

func TestPortsAndConnections(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	away := mk(t, s, KindSite, "Away", nil, nil)
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	far := mk(t, s, KindPlace, "Far room", &away.ID, nil)
	port := func(std, side string) Port { return Port{Standard: std, Side: side} }
	mkp := func(name string, parent int64, ports ...Port) Entry {
		e, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: name, ParentID: &parent, Ports: ports}}, "t")
		if err != nil {
			t.Fatal(name, err)
		}
		return e
	}
	// aliases resolve to the canonical name
	c := mkp("A-C cable", room.ID, port("usb typ a", SidePlug), port("Type-C", SidePlug))
	if c.Ports[0].Standard != "USB-A" || c.Ports[1].Standard != "USB-C" {
		t.Fatalf("canonical ports %+v", c.Ports)
	}
	mkp("C-HDMI adapter", room.ID, port("USB-C", SideSocket), port("HDMI", SidePlug))
	mkp("HDMI coupler", far.ID, Port{Standard: "HDMI", Side: SideSocket, Count: 2})
	mkp("HDMI cable", far.ID, port("HDMI", SidePlug), port("HDMI", SidePlug))
	mkp("AA battery", room.ID, port("Mignon", SidePlug))
	remote := mkp("Remote", room.ID, Port{Standard: "AA", Side: SideSocket, Count: 2})
	// a brand-new standard is learned
	mkp("Odd plug", room.ID, port("Foo-7", SidePlug), port("Foo-7", SidePlug))
	if canon, _ := s.ResolveStandard("foo 7"); canon != "Foo-7" {
		t.Fatalf("learned standard = %q", canon)
	}

	// laptop USB-A socket → monitor HDMI socket: A-C cable + C-HDMI adapter
	conns, err := s.FindConnection(Endpoint{"USB-A", SideSocket}, Endpoint{"HDMI", SideSocket}, ConnectOptions{Site: home.ID})
	if err != nil || len(conns) == 0 {
		t.Fatalf("no connection: %v", err)
	}
	if n := len(conns[0].Pieces); n != 2 || conns[0].Pieces[0].Name != "A-C cable" || conns[0].Pieces[1].Name != "C-HDMI adapter" || conns[0].OffSite != 0 {
		t.Fatalf("best = %+v", conns[0])
	}
	// HDMI plug → HDMI plug needs the coupler (socket ×2 – one port used twice)
	conns, _ = s.FindConnection(Endpoint{"HDMI", SidePlug}, Endpoint{"HDMI", SidePlug}, ConnectOptions{})
	if len(conns) == 0 || conns[0].Pieces[0].Name != "HDMI coupler" {
		t.Fatalf("coupler: %+v", conns)
	}
	// direct fit
	conns, _ = s.FindConnection(Endpoint{"HDMI", SidePlug}, Endpoint{"HDMI", SideSocket}, ConnectOptions{})
	if len(conns) != 1 || len(conns[0].Pieces) != 0 {
		t.Fatalf("direct: %+v", conns)
	}
	// batteries are not chain links
	if conns, _ := s.FindConnection(Endpoint{"AA", SideSocket}, Endpoint{"AA", SideSocket}, ConnectOptions{}); len(conns) != 0 {
		t.Fatalf("battery used as link: %+v", conns)
	}
	// what fits the remote? the AA battery
	pf, err := s.FitsForEntry(remote.ID)
	if err != nil || len(pf) != 1 || len(pf[0].Fits) != 1 || pf[0].Fits[0].Name != "AA battery" {
		t.Fatalf("fits: %+v %v", pf, err)
	}
	// search finds items by their ports
	if hits, _ := s.Search("hdmi", "", 10); len(hits) < 3 {
		t.Fatalf("port search: %+v", hits)
	}
	// ports only on items; switching to box drops them
	k := KindBox
	if _, err := s.Update(remote.ID, Patch{Kind: &k}, "t"); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Ports(remote.ID); len(p) != 0 {
		t.Fatalf("box kept ports: %+v", p)
	}
	if _, err := s.FindConnection(Endpoint{"Nope", SidePlug}, Endpoint{"HDMI", SidePlug}, ConnectOptions{}); err == nil {
		t.Fatal("unknown standard accepted")
	}
	if NormalizeStandard("Hohlstecker 5,5×2,1") != NormalizeStandard("hohlstecker 5.5x2.1") {
		t.Fatal("normalize")
	}
}

func TestInUseAndLoans(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Living room", &home.ID, nil)
	pi := mk(t, s, KindItem, "Raspberry Pi", &room.ID, nil)
	aa := mk(t, s, KindItem, "AA batteries", &room.ID, func(e *Entry) { e.Quantity = ptr(8) })

	if e, err := s.SetInUse(pi.ID, true, "home server", "t"); err != nil || !e.InUse || e.UseSince == 0 {
		t.Fatal(e, err)
	}
	// in use right away, when the item is added
	srv, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "NAS", ParentID: &room.ID, InUse: true, UseNote: "backups"}}, "t")
	if err != nil || !srv.InUse || srv.UseNote != "backups" || srv.UseSince == 0 {
		t.Fatalf("in use on create: %+v %v", srv, err)
	}
	if got, _ := s.Get(srv.ID); !got.InUse || got.UseNote != "backups" {
		t.Fatalf("not stored: %+v", got)
	}
	if h, _ := s.History(srv.ID, 5); len(h) != 2 || h[0].Action != "in_use" {
		t.Fatalf("history %+v", h)
	}
	if _, err := s.Create(NewEntry{Entry: Entry{Kind: KindBox, Name: "b", ParentID: &room.ID, InUse: true}}, "t"); err == nil {
		t.Fatal("box in use on create")
	}
	if _, err := s.SetInUse(room.ID, true, "", "t"); err == nil {
		t.Fatal("place set in use")
	}
	kids, _ := s.Children(&room.ID)
	for _, k := range kids {
		if k.ID == pi.ID && (!k.InUse || k.UseNote != "home server") {
			t.Fatalf("summary %+v", k)
		}
	}
	// a thing in use can't be lent at the same time
	if _, err := s.Lend(pi.ID, LendRequest{Holder: "Max"}, "t"); err == nil {
		t.Fatal("lent while in use")
	}
	if _, err := s.SetInUse(pi.ID, false, "", "t"); err != nil {
		t.Fatal(err)
	}
	// single thing: one loan at a time, no parts
	l, err := s.Lend(pi.ID, LendRequest{Holder: "Max", Due: "2000-01-01"}, "t")
	if err != nil || l.Quantity != nil {
		t.Fatal(l, err)
	}
	if _, err := s.Lend(pi.ID, LendRequest{Holder: "Eve"}, "t"); err == nil {
		t.Fatal("lent twice")
	}
	// counted: parts, never more than available; lending to "me" is taking it along = a use of the built-in project
	four := int64(4)
	if l, err := s.Lend(aa.ID, LendRequest{Holder: "me", Quantity: &four}, "t"); err != nil || l.UseID == 0 {
		t.Fatal(l, err)
	}
	five := int64(5)
	if _, err := s.Lend(aa.ID, LendRequest{Holder: "Eve", Quantity: &five}, "t"); err == nil {
		t.Fatal("lent more than available")
	}
	rest, err := s.Lend(aa.ID, LendRequest{Holder: "Eve"}, "t") // the remaining 4
	if err != nil || *rest.Quantity != 4 {
		t.Fatal(rest, err)
	}
	if _, err := s.Lend(aa.ID, LendRequest{Holder: "Bob", Due: "tomorrow"}, "t"); err == nil {
		t.Fatal("bad date or nothing left accepted")
	}
	open, _ := s.OpenLoans()
	if len(open) != 2 || open[0].Entry.Name != "Raspberry Pi" || !open[0].Overdue {
		t.Fatalf("open loans %+v", open)
	}
	full, _ := s.GetFull(aa.ID)
	if len(full.Loans) != 1 || len(full.Uses) != 1 || !full.Uses[0].Builtin || *full.Uses[0].Quantity != 4 {
		t.Fatalf("entry loans %+v uses %+v", full.Loans, full.Uses)
	}
	sum, _ := s.summaryWithPath(tree{}, aa.ID)
	if sum.Lent != 4 || sum.Used != 4 || sum.LentTo != "Eve" || !sum.InUse {
		t.Fatalf("summary %+v", sum)
	}
	if _, err := s.ReturnLoan(l.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReturnLoan(l.ID, "t"); err == nil {
		t.Fatal("returned twice")
	}
	if h, _ := s.History(pi.ID, 10); h[0].Action != "returned" {
		t.Fatalf("history %+v", h)
	}
	if hs, _ := s.Holders(); len(hs) != 2 { // "me" is no loan any more
		t.Fatalf("holders %v", hs)
	}
}

func TestDirectSite(t *testing.T) {
	s := open(t)
	car, err := s.Create(NewEntry{Entry: Entry{Kind: KindSite, Name: "Car", Direct: true}}, "t")
	if err != nil || !car.Direct {
		t.Fatal(car, err)
	}
	home := mk(t, s, KindSite, "Home", nil, nil)
	jack := mk(t, s, KindItem, "Jack", &car.ID, nil) // straight into the car
	mk(t, s, KindBox, "Trunk box", &car.ID, nil)
	if _, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "x", ParentID: &home.ID}}, ""); err == nil {
		t.Fatal("item directly in a normal site")
	}
	off := false
	if _, err := s.Update(car.ID, Patch{Direct: &off}, "t"); err == nil {
		t.Fatal("flag removed while items sit in the site")
	}
	if _, err := s.Move(jack.ID, home.ID, "t"); err == nil {
		t.Fatal("moved into a normal site")
	}
	on := true
	if _, err := s.Update(home.ID, Patch{Direct: &on}, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move(jack.ID, home.ID, "t"); err != nil {
		t.Fatal(err)
	}
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	if _, err := s.Update(room.ID, Patch{Direct: &on}, "t"); err == nil {
		t.Fatal("place marked direct")
	}
	sites, _ := s.Children(nil)
	if !sites[0].Direct || !sites[1].Direct {
		t.Fatalf("summaries %+v", sites)
	}
}

func TestTypes(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Living room", &home.ID, nil)
	office := mk(t, s, KindPlace, "Office", &home.ID, nil)
	pi1, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "Raspberry Pi 5", ParentID: &room.ID, Label: "home server",
		Category: "Computer", Description: "single board computer 8 GB", Ports: []Port{{Standard: "USB-C", Side: SideSocket}, {Standard: "Micro-HDMI", Side: SideSocket, Count: 2}}}}, "t")
	if err != nil || pi1.TypeID == nil || pi1.Label != "home server" || len(pi1.Ports) != 2 {
		t.Fatalf("%+v %v", pi1, err)
	}
	// same name (other spelling) → same type; its fields come from the type
	pi2 := mk(t, s, KindItem, " raspberry  pi 5 ", &office.ID, nil)
	if pi2.TypeID == nil || *pi2.TypeID != *pi1.TypeID || pi2.Name != "Raspberry Pi 5" || pi2.Description != "single board computer 8 GB" {
		t.Fatalf("second instance %+v", pi2)
	}
	// by type id, no name needed
	tid := *pi1.TypeID
	pi3, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, TypeID: &tid, ParentID: &office.ID}}, "t")
	if err != nil || pi3.Name != "Raspberry Pi 5" {
		t.Fatal(pi3, err)
	}
	// editing shared fields through one item changes the type for all
	cat := "SBC"
	if _, err := s.Update(pi2.ID, Patch{Category: &cat}, "t"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Get(pi1.ID); e.Category != "SBC" {
		t.Fatalf("category not shared: %+v", e)
	}
	// label is per item
	lbl := "spare"
	if _, err := s.Update(pi3.ID, Patch{Label: &lbl}, "t"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Get(pi1.ID); e.Label != "home server" {
		t.Fatal("label leaked")
	}
	// type page
	full, err := s.GetType(tid)
	if err != nil || full.Instances != 3 || len(full.Items) != 3 || full.Category != "SBC" || len(full.Ports) != 2 {
		t.Fatalf("type %+v %v", full, err)
	}
	// type search: by description and by typo, and items are found by type text and label
	for _, q := range []string{"board computer", "raspbery", "sbc", "micro-hdmi"} {
		ts, _ := s.Types(q, 10)
		if len(ts) == 0 || ts[0].ID != tid {
			t.Errorf("types %q: %+v", q, ts)
		}
	}
	// a match in an item's notes brings its type along (the type itself doesn't mention it)
	notes := "node pve-v01"
	if _, err := s.Update(pi1.ID, Patch{Notes: &notes}, "t"); err != nil {
		t.Fatal(err)
	}
	if ts, _ := s.Types("v01", 10); len(ts) != 1 || ts[0].ID != tid || ts[0].Via == "" {
		t.Errorf("types via item notes: %+v", ts)
	}
	if ts, _ := s.Types("zzz", 10); len(ts) != 0 {
		t.Errorf("nonsense matched %+v", ts)
	}
	if hits, _ := s.Search("home server", "", 10); len(hits) == 0 || hits[0].ID != pi1.ID {
		t.Errorf("label search %+v", hits)
	}
	if hits, _ := s.Search("board computer", "", 10); len(hits) != 3 {
		t.Errorf("type text search %+v", hits)
	}
	// renaming the type renames all items (lists, search)
	nn := "Raspberry Pi 5 8GB"
	if _, err := s.UpdateType(tid, TypeInput{Name: &nn}); err != nil {
		t.Fatal(err)
	}
	if kids, _ := s.Children(&office.ID); kids[0].Name != nn {
		t.Fatalf("rename not synced %+v", kids)
	}
	// switch an item to another (new) type
	other := "Raspberry Pi 4"
	if e, err := s.Update(pi3.ID, Patch{TypeName: &other}, "t"); err != nil || e.Name != other || *e.TypeID == tid {
		t.Fatalf("switch %+v %v", e, err)
	}
	if err := s.DeleteType(tid); err == nil {
		t.Fatal("deleted a type with items")
	}
	// item → box keeps the type's fields as its own, box → item gets a type
	k := KindBox
	b, err := s.Update(pi2.ID, Patch{Kind: &k}, "t")
	if err != nil || b.TypeID != nil || b.Category != "SBC" {
		t.Fatalf("to box %+v %v", b, err)
	}
	k = KindItem
	it, err := s.Update(pi2.ID, Patch{Kind: &k}, "t")
	if err != nil || it.TypeID == nil || *it.TypeID != tid {
		t.Fatalf("back to item %+v %v", it, err)
	}
	// connections use the type's ports for every instance
	conns, _ := s.FindConnection(Endpoint{"Micro-HDMI", SidePlug}, Endpoint{"Micro-HDMI", SidePlug}, ConnectOptions{})
	_ = conns // no cables yet – just must not fail
}

func TestProjects(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	pi := mk(t, s, KindItem, "Raspberry Pi", &room.ID, nil)
	cable := mk(t, s, KindItem, "HDMI cable", &room.ID, func(e *Entry) { e.Quantity = ptr(5) })
	// the built-in project is always there and listed first
	ps, _ := s.Projects(false)
	if len(ps) != 1 || !ps[0].Builtin {
		t.Fatalf("projects %+v", ps)
	}
	def := ps[0].ID
	// a new project by name, inline
	u, err := s.StartUse(pi.ID, UseRequest{Project: "Media center", Note: "living room"}, "t")
	if err != nil || u.ProjectID == nil || u.Project != "Media center" {
		t.Fatal(u, err)
	}
	two := int64(2)
	if _, err := s.StartUse(cable.ID, UseRequest{ProjectID: u.ProjectID, Quantity: &two}, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartUse(cable.ID, UseRequest{Project: "with me", Quantity: &two}, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartUse(cable.ID, UseRequest{Project: "Other", Quantity: &two}, "t"); err == nil {
		t.Fatal("used more than available")
	}
	if e, _ := s.Get(pi.ID); !e.InUse || e.UseNote != "Media center – living room" {
		t.Fatalf("cache %+v", e)
	}
	mc, err := s.GetProject(*u.ProjectID)
	if err != nil || len(mc.Uses) != 2 || mc.Uses[0].Entry == nil || len(mc.Uses[0].Entry.Path) != 2 {
		t.Fatalf("project %+v %v", mc, err)
	}
	if dp, _ := s.GetProject(def); len(dp.Uses) != 1 || *dp.Uses[0].Quantity != 2 {
		t.Fatalf("default project %+v", dp)
	}
	// renaming the project updates the items' in-use text
	nn := "Home cinema"
	if _, err := s.UpdateProject(*u.ProjectID, ProjectPatch{Name: &nn}); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Get(pi.ID); e.UseNote != "Home cinema – living room" {
		t.Fatalf("renamed cache %+v", e)
	}
	// finishing with release ends its uses but keeps them as history
	if _, err := s.FinishProject(*u.ProjectID, true, "t"); err != nil {
		t.Fatal(err)
	}
	if e, _ := s.Get(pi.ID); e.InUse {
		t.Fatal("still in use after finish+release")
	}
	mc, _ = s.GetProject(*u.ProjectID)
	if mc.Status != ProjectFinished || len(mc.Uses) != 0 || len(mc.Was) != 2 {
		t.Fatalf("finished %+v", mc)
	}
	if _, err := s.StartUse(pi.ID, UseRequest{ProjectID: u.ProjectID}, "t"); err == nil {
		t.Fatal("used for a finished project")
	}
	if err := s.DeleteProject(*u.ProjectID); err == nil {
		t.Fatal("deleted a project with history")
	}
	if _, err := s.FinishProject(def, false, "t"); err == nil {
		t.Fatal("finished the built-in project")
	}
	if err := s.DeleteProject(def); err == nil {
		t.Fatal("deleted the built-in project")
	}
	// add an item in use for a project in one go
	it, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "Drill", ParentID: &room.ID, InUse: true, UseNote: "shelf"}, UseProject: "Kitchen"}, "t")
	if err != nil || !it.InUse {
		t.Fatal(it, err)
	}
	if id, _ := s.ProjectByName("kitchen"); id == 0 {
		t.Fatal("project not created inline")
	}
}

func TestUsesMigration(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Room", &home.ID, nil)
	pi := mk(t, s, KindItem, "Pi", &room.ID, nil)
	aa := mk(t, s, KindItem, "AA", &room.ID, func(e *Entry) { e.Quantity = ptr(8) })
	// simulate an old database: flag + loan to oneself, no uses, migration not yet run
	_, _ = s.db.Exec(`DELETE FROM uses`)
	_, _ = s.db.Exec(`DELETE FROM meta WHERE key = 'uses_v1'`)
	_, _ = s.db.Exec(`UPDATE entries SET in_use = 1, in_use_note = 'server', in_use_since = 5 WHERE id = ?`, pi.ID)
	_, _ = s.db.Exec(`INSERT INTO loans(entry_id, holder, quantity, since, due) VALUES (?, 'ich', 3, 7, '2030-01-01')`, aa.ID)
	s.Close()
	s, err = Open(Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if us, _ := s.EntryUses(pi.ID); len(us) != 1 || us[0].Note != "server" || us[0].ProjectID != nil {
		t.Fatalf("flag not migrated: %+v", us)
	}
	if us, _ := s.EntryUses(aa.ID); len(us) != 1 || !us[0].Builtin || *us[0].Quantity != 3 {
		t.Fatalf("loan to me not migrated: %+v", us)
	}
	if ls, _ := s.EntryLoans(aa.ID); len(ls) != 0 {
		t.Fatalf("loan still open: %+v", ls)
	}
}

func TestAccessories(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Office", &home.ID, nil)
	shelf := mk(t, s, KindPlace, "Shelf", &home.ID, nil)
	box := mk(t, s, KindBox, "Box 12", &room.ID, nil)
	printer := mk(t, s, KindItem, "Label printer", &room.ID, nil)
	cable := mk(t, s, KindItem, "USB mini cable", &box.ID, nil)
	cable2 := mk(t, s, KindItem, "Spare USB mini cable", &box.ID, nil)
	tape := mk(t, s, KindItem, "Tape 24mm", &room.ID, func(e *Entry) { e.Quantity = ptr(3) })

	// attach: the cable goes where the printer is
	got, err := s.Attach(cable.ID, printer.ID, "t")
	if err != nil {
		t.Fatal(err)
	}
	if got.GoesWith == nil || *got.GoesWith != printer.ID || !got.Attached || *got.ParentID != room.ID {
		t.Fatalf("attached = %+v", got)
	}
	if _, err := s.Attach(tape.ID, printer.ID, "t"); err != nil {
		t.Fatal(err)
	}
	// rules: no loops, items only, not itself
	if _, err := s.Attach(printer.ID, cable.ID, "t"); err == nil {
		t.Fatal("loop accepted (printer would belong to its own cable)")
	}
	if _, err := s.Attach(box.ID, printer.ID, "t"); err == nil {
		t.Fatal("box attached")
	}
	if _, err := s.Attach(printer.ID, printer.ID, "t"); err == nil {
		t.Fatal("self attach accepted")
	}
	// the main item moves → attached accessories come along
	if _, err := s.Move(printer.ID, home.ID, "t"); err == nil {
		t.Fatal("item moved directly into a site")
	}
	cupboard := shelf
	if _, err := s.Move(printer.ID, cupboard.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Get(cable.ID); *c.ParentID != cupboard.ID || !c.Attached {
		t.Fatalf("cable after main moved: %+v", c)
	}
	f, err := s.GetFull(printer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Accs) != 2 {
		t.Fatalf("accessories = %+v", f.Accs)
	}
	// search for the main item's name finds its accessories too
	hits, _ := s.Search("label printer", "", 10)
	foundCable := false
	for _, h := range hits {
		if h.ID == cable.ID && h.MainName == "Label printer" {
			foundCable = true
		}
	}
	if !foundCable {
		t.Fatalf("search hits = %+v", hits)
	}
	// taking along takes the attached ones too; ending ends theirs
	u, err := s.StartUse(printer.ID, UseRequest{Project: "me"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Along) != 2 {
		t.Fatalf("along = %v skipped = %v", u.Along, u.Skipped)
	}
	if c, _ := s.Get(tape.ID); !c.InUse {
		t.Fatal("tape not in use with the printer")
	}
	if _, err := s.EndUse(u.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Get(cable.ID); c.InUse {
		t.Fatal("cable still in use after the printer's use ended")
	}
	// without accessories
	no := false
	u, _ = s.StartUse(printer.ID, UseRequest{WithAccessories: &no}, "t")
	if len(u.Along) != 0 {
		t.Fatalf("along = %v", u.Along)
	}
	s.EndUse(u.ID, "t")
	// lending: together, returned together; one already lent is skipped
	if _, err := s.Lend(cable.ID, LendRequest{Holder: "Anna"}, "t"); err != nil {
		t.Fatal(err)
	}
	l, err := s.Lend(printer.ID, LendRequest{Holder: "Ben", Due: "2030-01-01"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Along) != 1 || len(l.Skipped) != 1 {
		t.Fatalf("lend along = %v skipped = %v", l.Along, l.Skipped)
	}
	if _, err := s.ReturnLoan(l.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if ls, _ := s.EntryLoans(tape.ID); len(ls) != 0 {
		t.Fatalf("tape loans still open: %+v", ls)
	}
	if ls, _ := s.EntryLoans(cable.ID); len(ls) != 1 {
		t.Fatalf("Anna's loan of the cable must stay: %+v", ls)
	}
	// moving an attached accessory on its own takes it out (it still belongs)
	if _, err := s.Move(cable.ID, room.ID, "t"); err != nil {
		t.Fatal(err)
	}
	c, _ := s.Get(cable.ID)
	if c.Attached || c.GoesWith == nil {
		t.Fatalf("cable after own move: %+v", c)
	}
	if _, err := s.Move(printer.ID, room.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Get(cable.ID); *c.ParentID != room.ID {
		t.Fatal("taken-out cable moved with the printer")
	}
	// put back, take out into the box, detach for good
	if _, err := s.Attach(cable.ID, printer.ID, "t"); err != nil {
		t.Fatal(err)
	}
	c, err = s.TakeOut(cable.ID, &box.ID, true, "t")
	if err != nil || c.Attached || *c.ParentID != box.ID || c.GoesWith == nil {
		t.Fatalf("take out: %+v %v", c, err)
	}
	c, err = s.TakeOut(cable.ID, nil, false, "t")
	if err != nil || c.GoesWith != nil {
		t.Fatalf("detach: %+v %v", c, err)
	}
	// a different cable instead
	if _, err := s.Attach(cable2.ID, printer.ID, "t"); err != nil {
		t.Fatal(err)
	}
	// created right away as an accessory: it lands in the main item's place
	pw, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "Power adapter", GoesWith: &printer.ID}}, "t")
	if err != nil || pw.GoesWith == nil || !pw.Attached || pw.ParentID == nil || *pw.ParentID != room.ID {
		t.Fatalf("create as accessory: %+v %v", pw, err)
	}
	if _, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "x", GoesWith: &printer.ID, ParentID: &box.ID}}, "t"); err == nil {
		t.Fatal("accessory created in another place than its main item")
	}
	if y, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "y", GoesWith: &pw.ID}}, "t"); err != nil || y.ParentID == nil || *y.ParentID != room.ID {
		t.Fatalf("accessory of an accessory: %+v %v", y, err)
	} else {
		s.Delete(y.ID, "t")
	}
	if _, err := s.Create(NewEntry{Entry: Entry{Kind: KindBox, Name: "z", GoesWith: &printer.ID}}, "t"); err == nil {
		t.Fatal("box created as accessory")
	}
	// deleting the main item frees its accessories
	if _, err := s.Delete(printer.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Get(pw.ID); c.GoesWith != nil || c.Attached {
		t.Fatalf("power adapter after main deleted: %+v", c)
	}
	if c, _ := s.Get(cable2.ID); c.GoesWith != nil || c.Attached || *c.ParentID != room.ID {
		t.Fatalf("after main deleted: %+v", c)
	}
	// history on both sides
	h, _ := s.History(cable.ID, 50)
	actions := map[string]bool{}
	for _, ev := range h {
		actions[ev.Action] = true
	}
	for _, a := range []string{"attached", "taken out", "detached", "moved"} {
		if !actions[a] {
			t.Fatalf("cable history lacks %q: %+v", a, h)
		}
	}
}

func TestAccessoryJoinsMainUse(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Office", &home.ID, nil)
	shelf := mk(t, s, KindPlace, "Shelf", &home.ID, nil)
	printer := mk(t, s, KindItem, "Label printer", &room.ID, nil)
	cable := mk(t, s, KindItem, "USB cable", &shelf.ID, nil)
	tape := mk(t, s, KindItem, "Tape", &shelf.ID, nil)
	u, err := s.StartUse(printer.ID, UseRequest{Project: "Labels"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	// attaching joins the main item's use (default)
	r, err := s.AttachJoin(cable.ID, printer.ID, JoinOpts{}, "t")
	if err != nil || len(r.Joined) != 1 || !r.InUse {
		t.Fatalf("join: %+v %v", r, err)
	}
	// declined: attached, but not in use
	no := false
	r, err = s.AttachJoin(tape.ID, printer.ID, JoinOpts{JoinUse: &no}, "t")
	if err != nil || len(r.Joined) != 0 || r.InUse {
		t.Fatalf("declined: %+v %v", r, err)
	}
	// created as an accessory: joins too, and the report says so
	rep := &JoinReport{}
	pw, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "Power adapter", GoesWith: &printer.ID}, Report: rep}, "t")
	if err != nil || !pw.InUse || len(rep.Joined) != 1 {
		t.Fatalf("create joined: %+v %+v %v", pw, rep, err)
	}
	// taking it out needs another place than the main item's, and ends the joined use
	if _, err := s.TakeOut(cable.ID, nil, true, "t"); err == nil {
		t.Fatal("take out without a place accepted")
	}
	if _, err := s.TakeOut(cable.ID, &room.ID, true, "t"); err == nil {
		t.Fatal("take out into the main item's place accepted")
	}
	c, err := s.TakeOut(cable.ID, &shelf.ID, true, "t")
	if err != nil || c.InUse || c.Attached {
		t.Fatalf("take out: %+v %v", c, err)
	}
	// detaching without a place keeps it (and its use) where it is
	d, err := s.TakeOut(pw.ID, nil, false, "t")
	if err != nil || d.GoesWith != nil || !d.InUse {
		t.Fatalf("detach in place: %+v %v", d, err)
	}
	// the main item's use ending ends the linked use of a joined accessory, not others
	s.Attach(cable.ID, printer.ID, "t")
	if c, _ := s.Get(cable.ID); !c.InUse {
		t.Fatal("put back did not join the use")
	}
	s.EndUse(u.ID, "t")
	if c, _ := s.Get(cable.ID); c.InUse {
		t.Fatal("cable still in use after the printer's use ended")
	}
	// loans: put back while the main item is lent → lent along, returned with it
	l, err := s.Lend(printer.ID, LendRequest{Holder: "Max"}, "t")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Along) != 2 { // cable + tape (attached, free)
		t.Fatalf("along = %v skipped = %v", l.Along, l.Skipped)
	}
	nb := mk(t, s, KindItem, "Spare tape", &shelf.ID, nil)
	r, err = s.AttachJoin(nb.ID, printer.ID, JoinOpts{}, "t")
	if err != nil || len(r.Joined) != 1 {
		t.Fatalf("join loan: %+v %v", r, err)
	}
	s.ReturnLoan(l.ID, "t")
	if ls, _ := s.EntryLoans(nb.ID); len(ls) != 0 {
		t.Fatalf("joined loan still open: %+v", ls)
	}
}

func TestTakenOutInPlaceMigration(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	room := mk(t, s, KindPlace, "Office", &home.ID, nil)
	printer := mk(t, s, KindItem, "Printer", &room.ID, nil)
	cable := mk(t, s, KindItem, "Cable", &room.ID, nil)
	s.Attach(cable.ID, printer.ID, "t")
	// the old "take out, leave it here" state
	s.db.Exec(`UPDATE entries SET attached = 0 WHERE id = ?`, cable.ID)
	s.db.Exec(`DELETE FROM meta WHERE key = 'takeout_v1'`)
	if err := s.ensureAccessories(); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Get(cable.ID); !c.Attached {
		t.Fatal("taken-out accessory lying with its main item was not attached again")
	}
}

func TestNestedAccessories(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	office := mk(t, s, KindPlace, "Office", &home.ID, nil)
	shelf := mk(t, s, KindPlace, "Shelf", &home.ID, nil)
	cellar := mk(t, s, KindPlace, "Cellar", &home.ID, nil)
	printer := mk(t, s, KindItem, "Label printer", &office.ID, nil)
	psu := mk(t, s, KindItem, "Power supply", &shelf.ID, nil)
	iec := mk(t, s, KindItem, "IEC cable", &cellar.ID, nil)
	// cable → power supply first, then power supply → printer: the cable comes along
	if _, err := s.Attach(iec.ID, psu.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Attach(psu.ID, printer.ID, "t"); err != nil {
		t.Fatal(err)
	}
	where := func(id int64) int64 { e, _ := s.Get(id); return *e.ParentID }
	if where(psu.ID) != office.ID || where(iec.ID) != office.ID {
		t.Fatal("attached subtree not with the top item")
	}
	// no loops
	if _, err := s.Attach(printer.ID, iec.ID, "t"); err == nil {
		t.Fatal("loop accepted")
	}
	// tree shown under the printer with depths, chain on the cable
	f, _ := s.GetFull(printer.ID)
	if len(f.Accs) != 2 || f.Accs[0].ID != psu.ID || f.Accs[0].Depth != 1 || f.Accs[1].ID != iec.ID || f.Accs[1].Depth != 2 {
		t.Fatalf("tree = %+v", f.Accs)
	}
	c, _ := s.GetFull(iec.ID)
	if len(c.Chain) != 2 || c.Chain[0].ID != psu.ID || c.Chain[1].ID != printer.ID {
		t.Fatalf("chain = %+v", c.Chain)
	}
	// search by the top item's name finds the nested cable
	hits, _ := s.Search("label printer", "", 20)
	found := false
	for _, h := range hits {
		found = found || h.ID == iec.ID
	}
	if !found {
		t.Fatal("nested accessory not found by the top item's name")
	}
	// the printer moves → everything attached follows
	if _, err := s.Move(printer.ID, cellar.ID, "t"); err != nil {
		t.Fatal(err)
	}
	if where(psu.ID) != cellar.ID || where(iec.ID) != cellar.ID {
		t.Fatal("subtree did not move along")
	}
	// taking along: recursive, and ending ends all the way down
	u, err := s.StartUse(printer.ID, UseRequest{Project: "me"}, "t")
	if err != nil || len(u.Along) != 2 {
		t.Fatalf("along = %v %v", u.Along, err)
	}
	s.EndUse(u.ID, "t")
	if e, _ := s.Get(iec.ID); e.InUse {
		t.Fatal("nested use not ended")
	}
	// lending: recursive, returned all the way down
	l, err := s.Lend(printer.ID, LendRequest{Holder: "Max"}, "t")
	if err != nil || len(l.Along) != 2 {
		t.Fatalf("lend along = %v %v", l.Along, err)
	}
	s.ReturnLoan(l.ID, "t")
	if ls, _ := s.EntryLoans(iec.ID); len(ls) != 0 {
		t.Fatal("nested loan not returned")
	}
	// taking out the power supply takes its attached cable with it; the cable stays attached to it
	if _, err := s.TakeOut(psu.ID, &shelf.ID, true, "t"); err != nil {
		t.Fatal(err)
	}
	if where(psu.ID) != shelf.ID || where(iec.ID) != shelf.ID {
		t.Fatal("taken-out middle item left its cable behind")
	}
	if e, _ := s.Get(iec.ID); !e.Attached || *e.GoesWith != psu.ID {
		t.Fatal("cable no longer attached to the power supply")
	}
	// depth limit
	parent := iec.ID
	for i := 0; i < maxAccessoryDepth; i++ {
		x, err := s.Create(NewEntry{Entry: Entry{Kind: KindItem, Name: "deep", GoesWith: &parent}}, "t")
		if err != nil {
			if i < maxAccessoryDepth-3 {
				t.Fatalf("level %d refused too early: %v", i, err)
			}
			return
		}
		parent = x.ID
	}
	t.Fatal("no depth limit")
}

func TestMoveQuantity(t *testing.T) {
	s := open(t)
	home := mk(t, s, KindSite, "Home", nil, nil)
	office := mk(t, s, KindPlace, "Office", &home.ID, nil)
	living := mk(t, s, KindPlace, "Living room", &home.ID, nil)
	box := mk(t, s, KindBox, "Box 4", &office.ID, nil)
	plugs := mk(t, s, KindItem, "Smart plug", &box.ID, func(e *Entry) { e.Quantity = ptr(6) })
	// first move: a new entry of the same type at the target, marked in use
	r, err := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 1, To: living.ID, InUse: true, Project: "Lights", Note: "TV corner"}, "t")
	if err != nil || r.Merged || *r.Source.Quantity != 5 || *r.Target.Quantity != 1 || *r.Target.TypeID != *plugs.TypeID || r.Use == nil {
		t.Fatalf("first move: %+v %v", r, err)
	}
	if e, _ := s.Get(r.Target.ID); !e.InUse {
		t.Fatal("moved piece not in use")
	}
	// second move: merges into that entry
	r2, err := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 2, To: living.ID}, "t")
	if err != nil || !r2.Merged || r2.Target.ID != r.Target.ID || *r2.Target.Quantity != 3 || *r2.Source.Quantity != 3 {
		t.Fatalf("merge: %+v %v", r2, err)
	}
	// a labelled entry is different stock: no merge
	if _, err := s.Update(r.Target.ID, Patch{Label: strp("TV corner")}, "t"); err != nil {
		t.Fatal(err)
	}
	r3, _ := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 1, To: living.ID}, "t")
	if r3.Merged {
		t.Fatal("merged into a labelled entry")
	}
	// only free pieces
	s.StartUse(plugs.ID, UseRequest{Quantity: ptr(1)}, "t")
	if _, err := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 2, To: living.ID}, "t"); err == nil {
		t.Fatal("moved pieces that are in use")
	}
	if _, err := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 1, To: box.ID}, "t"); err == nil {
		t.Fatal("moved to where it already is")
	}
	// the last free one: the source is not at 0 (one is in use) …
	r4, _ := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 1, To: living.ID}, "t")
	if r4.SourceEmpty {
		t.Fatal("source reported empty while one piece is in use there")
	}
	// … after ending that use, moving it empties the source (reported, not deleted)
	us, _ := s.EntryUses(plugs.ID)
	s.EndUse(us[0].ID, "t")
	r5, err := s.MoveQuantity(plugs.ID, MoveQtyRequest{Quantity: 1, To: living.ID}, "t")
	if err != nil || !r5.SourceEmpty {
		t.Fatalf("empty source: %+v %v", r5, err)
	}
	if _, err := s.Get(plugs.ID); err != nil {
		t.Fatal("empty source was deleted")
	}
	// type total unchanged: 6
	var total int64
	s.db.QueryRow(`SELECT SUM(quantity) FROM entries WHERE type_id = ?`, *plugs.TypeID).Scan(&total)
	if total != 6 {
		t.Fatalf("type total = %d", total)
	}
	// not counted: refused
	lamp := mk(t, s, KindItem, "Lamp", &office.ID, nil)
	if _, err := s.MoveQuantity(lamp.ID, MoveQtyRequest{Quantity: 1, To: living.ID}, "t"); err == nil {
		t.Fatal("moved part of a single thing")
	}
}

func strp(v string) *string { return &v }

func TestStandardsSeedUpgrade(t *testing.T) {
	s := open(t)
	sts, _ := s.Standards("C14")
	if len(sts) == 0 || sts[0].Name != "IEC C13/C14" || !strings.Contains(sts[0].Desc, "C14 = Eingang am Gerät") {
		t.Fatalf("IEC C13/C14 = %+v", sts)
	}
	// a database seeded by an older version: new built-ins and descriptions arrive, user standards stay as they are
	s.db.Exec(`UPDATE standards SET description = ''`)
	s.db.Exec(`DELETE FROM standards WHERE name = 'IEC C15/C16'`)
	s.db.Exec(`INSERT INTO standards(name, name_norm, family, neutral, builtin, description) VALUES ('Mein Stecker', 'meinstecker', '', 0, 0, 'eigene Notiz')`)
	s.db.Exec(`UPDATE meta SET value = '1' WHERE key = 'standards_seed'`)
	if err := s.ensurePorts(); err != nil {
		t.Fatal(err)
	}
	if id, canon, _ := lookupStandard(s.db, "Warmgerätestecker"); id == 0 || canon != "IEC C15/C16" {
		t.Fatal("new built-in standard missing after upgrade")
	}
	all, _ := s.Standards("")
	for _, st := range all {
		if st.Name == "Schuko" && st.Desc == "" {
			t.Fatal("description not filled on upgrade")
		}
		if st.Name == "Mein Stecker" && st.Desc != "eigene Notiz" {
			t.Fatal("user standard changed")
		}
	}
	// descriptions are searchable
	if w, _ := s.Standards("Wasserkocher"); len(w) == 0 || w[0].Name != "IEC C15/C16" {
		t.Fatalf("search by description = %+v", w)
	}
}

// Every built-in name and alias must lead to its own standard: a name or alias that normalizes like another one would
// silently merge two standards (or drop the newer one) when the catalogue is seeded.
func TestSeedStandardsResolve(t *testing.T) {
	s := open(t)
	owner := map[string]string{}
	for _, st := range seedStandards {
		if n := len([]rune(st.Name)); n > 60 {
			t.Errorf("%q: name too long (%d)", st.Name, n)
		}
		if st.Desc == "" || st.Family == "" {
			t.Errorf("%q: family and description required", st.Name)
		}
		for _, k := range append([]string{st.Name}, st.Aliases...) {
			n := NormalizeStandard(k)
			if prev, ok := owner[n]; ok && prev != st.Name {
				t.Errorf("%q (%s) collides with %q", k, st.Name, prev)
			}
			owner[n] = st.Name
			if _, canon, _ := lookupStandard(s.db, k); canon != st.Name {
				t.Errorf("%q resolves to %q, want %q", k, canon, st.Name)
			}
		}
	}
	if id, canon, _ := lookupStandard(s.db, "midi"); id == 0 || canon != "MIDI (DIN 5-pol)" {
		t.Fatalf("midi = %q", canon)
	}
}
