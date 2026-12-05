package store

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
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
	if _, err := s.SetInUse(room.ID, true, "", "t"); err == nil {
		t.Fatal("place set in use")
	}
	kids, _ := s.Children(&room.ID)
	for _, k := range kids {
		if k.ID == pi.ID && (!k.InUse || k.UseNote != "home server") {
			t.Fatalf("summary %+v", k)
		}
	}
	// single thing: one loan at a time, no parts
	l, err := s.Lend(pi.ID, LendRequest{Holder: "Max", Due: "2000-01-01"}, "t")
	if err != nil || l.Quantity != nil {
		t.Fatal(l, err)
	}
	if _, err := s.Lend(pi.ID, LendRequest{Holder: "Eve"}, "t"); err == nil {
		t.Fatal("lent twice")
	}
	// counted: parts, never more than available
	four := int64(4)
	if _, err := s.Lend(aa.ID, LendRequest{Holder: "me", Quantity: &four}, "t"); err != nil {
		t.Fatal(err)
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
	if len(open) != 3 || open[0].Entry.Name != "Raspberry Pi" || !open[0].Overdue {
		t.Fatalf("open loans %+v", open)
	}
	full, _ := s.GetFull(aa.ID)
	if len(full.Loans) != 2 {
		t.Fatalf("entry loans %+v", full.Loans)
	}
	sum, _ := s.summaryWithPath(tree{}, aa.ID)
	if sum.Lent != 8 || sum.LentTo != "me" {
		t.Fatalf("summary lent %+v", sum)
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
	if hs, _ := s.Holders(); len(hs) != 3 {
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
