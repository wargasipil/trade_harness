package risk

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultsValid(t *testing.T) {
	if err := Defaults().Validate(); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(t.TempDir()) // no file: the defaults
	if err != nil || cfg.MaxDailyLoss != 30 || cfg.Tracks["scalp"].SessionStopLosses != 3 {
		t.Fatalf("%v %+v", err, cfg)
	}
}

func TestConfigOverrides(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{"max_lot": 0.05, "news": {"before_min": 30},
		"tracks": {"scalp": {"max_spread": 0.5}}}`))
	if err != nil {
		t.Fatal(err)
	}
	sc := cfg.Tracks["scalp"]
	if cfg.MaxLot != 0.05 || cfg.News.BeforeMin != 30 || cfg.News.AfterMin != 15 || cfg.News.File != FileNews {
		t.Fatalf("top level: %+v", cfg)
	}
	if sc.MaxSpread != 0.5 || sc.SessionStopLosses != 3 || sc.Session == nil || sc.Session.Start != "20:00" {
		t.Fatalf("scalp kept its other defaults? %+v", sc)
	}
	if _, ok := cfg.Tracks["m15"]; !ok {
		t.Fatal("m15 dropped")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	// The defaults are not shared with the parsed config.
	if Defaults().Tracks["scalp"].MaxSpread != 0.35 {
		t.Fatal("defaults changed")
	}
}

func TestConfigNamesEveryWrongField(t *testing.T) {
	cfg, err := ParseConfig([]byte(`{
		"currency": "usd", "utc_offset": "7", "day_start": "25:00", "risk_percent": 50, "max_lot": 0,
		"max_open_total": 0, "max_daily_loss": -1, "max_quote_age": "soon",
		"news": {"file": "", "before_min": -1, "after_min": 2000},
		"instruments": [{"name": "", "contract_size": 0, "lot_step": 0, "lot_min": -1}],
		"tracks": {"scalp": {"max_spread": 0, "session": null, "session_stop_losses": 0, "max_trades_per_session": 0},
		           "m15": {"max_open": 0, "max_spread": -1, "session": {"start": "09:00", "end": "09:00"}},
		           "Bad": {"max_open": 1}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	err = cfg.Validate()
	if err == nil {
		t.Fatal("valid?")
	}
	for _, f := range []string{"currency", "utc_offset", "day_start", "risk_percent", "max_lot", "max_open_total",
		"max_daily_loss", "max_quote_age", "news.file", "news.before_min", "news.after_min",
		"instruments[0].name", "instruments[0].contract_size", "instruments[0].lot_step", "instruments[0].lot_min",
		"tracks.scalp.max_spread", "tracks.scalp.session", "tracks.scalp.session_stop_losses", "tracks.scalp.max_trades_per_session",
		"tracks.m15.max_open", "tracks.m15.max_spread", "tracks.m15.session", "tracks.Bad"} {
		if !strings.Contains(err.Error(), f+":") {
			t.Errorf("%s not named in:\n%v", f, err)
		}
	}
}

func TestConfigRefusesUnknownFields(t *testing.T) {
	for _, s := range []string{`{"max_lots": 1}`, `{"tracks": {"scalp": {"maxspread": 1}}}`, `{"news": {"files": "x"}}`} {
		if _, err := ParseConfig([]byte(s)); err == nil {
			t.Errorf("%s accepted", s)
		}
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, FileConfig), []byte(`{"risk_percent": 9}`), 0o644)
	if _, err := LoadConfig(dir); err == nil || !strings.Contains(err.Error(), "risk_percent") {
		t.Fatalf("LoadConfig: %v", err)
	}
}

func TestDayAndSession(t *testing.T) {
	c := Defaults()
	// Day boundary 00:00 WIB = 17:00 UTC.
	for _, x := range []struct {
		utc  time.Time
		want string
	}{
		{time.Date(2026, 12, 2, 16, 59, 59, 0, time.UTC), "2026-12-02"},
		{time.Date(2026, 12, 2, 17, 0, 0, 0, time.UTC), "2026-12-03"},
	} {
		if _, k := c.dayStart(x.utc); k != x.want {
			t.Errorf("%v: day %s, want %s", x.utc, k, x.want)
		}
	}
	c.DayStart = "05:00"
	if s, k := c.dayStart(time.Date(2026, 12, 3, 4, 0, 0, 0, wib)); k != "2026-12-02" || s.UTC().Hour() != 22 {
		t.Errorf("05:00 boundary: %v %s", s, k)
	}
	// A window across midnight.
	w := &Window{Start: "22:00", End: "02:00"}
	for _, x := range []struct {
		at   time.Time
		in   bool
		key  string
		name string
	}{
		{time.Date(2026, 12, 2, 21, 59, 0, 0, wib), false, "", "before"},
		{time.Date(2026, 12, 2, 22, 0, 0, 0, wib), true, "2026-12-02T22:00", "start"},
		{time.Date(2026, 12, 3, 1, 59, 0, 0, wib), true, "2026-12-02T22:00", "after midnight"},
		{time.Date(2026, 12, 3, 2, 0, 0, 0, wib), false, "", "end"},
	} {
		in, _, key := c.session(w, x.at)
		if in != x.in || key != x.key {
			t.Errorf("%s: %v %q", x.name, in, key)
		}
	}
}

// TestNoResetAPI: the package must offer no way to clear the kill switch
// or write the config; only `trade_harness risk reset` clears it.
func TestNoResetAPI(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			for _, d := range f.Decls {
				fd, ok := d.(*ast.FuncDecl)
				if !ok || !fd.Name.IsExported() {
					continue
				}
				n := strings.ToLower(fd.Name.Name)
				for _, bad := range []string{"reset", "untrip", "clear", "writeconfig", "saveconfig", "setlimit", "setconfig"} {
					if strings.Contains(n, bad) && !(fd.Recv != nil && recvName(fd) == "Static") {
						t.Errorf("%s: exported %s looks like a way around the limits", name, fd.Name.Name)
					}
				}
			}
			src, _ := os.ReadFile(name)
			if strings.Contains(string(src), "FileConfig") && strings.Contains(string(src), "WriteFile") {
				t.Errorf("%s may write the config", name)
			}
		}
	}
}

func recvName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return ""
	}
	switch x := fd.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := x.X.(*ast.Ident); ok {
			return id.Name
		}
	case *ast.Ident:
		return x.Name
	}
	return ""
}

func TestTripLog(t *testing.T) {
	dir := t.TempDir()
	if err := Trip(dir, "", "cli", t0); err == nil {
		t.Fatal("trip without a reason")
	}
	Trip(dir, "first", "cli", t0)
	Trip(dir, "second", "ui", t0.Add(time.Minute))
	k, _ := ReadKill(dir)
	if !k.Tripped || k.Reason != "first" || k.By != "cli" {
		t.Fatalf("%+v", k)
	}
	log, _ := ReadKillLog(dir)
	if len(log) != 2 || log[1].Reason != "second" {
		t.Fatalf("%+v", log)
	}
}
