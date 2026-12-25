package thermal

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func zone(t *testing.T, dir, name, typ, milli string) {
	t.Helper()
	z := filepath.Join(dir, name)
	if err := os.MkdirAll(z, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(z, "type"), []byte(typ+"\n"), 0o644)
	os.WriteFile(filepath.Join(z, "temp"), []byte(milli+"\n"), 0o644)
}

func TestCPUPrefersThePackageZone(t *testing.T) {
	dir := t.TempDir()
	zone(t, dir, "thermal_zone0", "acpitz", "90000")
	zone(t, dir, "thermal_zone1", "x86_pkg_temp", "61500")
	zone(t, dir, "thermal_zone2", "iwlwifi_1", "99000")
	c, err := New(Config{ThermalDir: dir, HwmonDir: t.TempDir()}).CPU()
	if err != nil || c != 61.5 {
		t.Fatalf("%v %v", c, err)
	}
}

func TestCPUFallsBackToHwmonThenAnyZone(t *testing.T) {
	td, hw := t.TempDir(), t.TempDir()
	zone(t, td, "thermal_zone0", "acpitz", "55000")
	h := filepath.Join(hw, "hwmon3")
	os.MkdirAll(h, 0o755)
	os.WriteFile(filepath.Join(h, "name"), []byte("coretemp\n"), 0o644)
	os.WriteFile(filepath.Join(h, "temp1_input"), []byte("72000\n"), 0o644)
	if c, err := New(Config{ThermalDir: td, HwmonDir: hw}).CPU(); err != nil || c != 72 {
		t.Fatalf("hwmon: %v %v", c, err)
	}
	if c, err := New(Config{ThermalDir: td, HwmonDir: t.TempDir()}).CPU(); err != nil || c != 55 {
		t.Fatalf("any zone: %v %v", c, err)
	}
	if _, err := New(Config{ThermalDir: t.TempDir(), HwmonDir: t.TempDir()}).CPU(); err == nil {
		t.Fatal("nothing to read is an error")
	}
}

func TestGPUFile(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "gpu-temp")
	now := time.Now()
	th := New(Config{GPUFile: f, Now: func() time.Time { return now }})
	if _, err := th.GPU(); err == nil {
		t.Fatal("no file yet")
	}
	os.WriteFile(f, []byte("64\n66\n"), 0o644)
	if c, err := th.GPU(); err != nil || c != 66 {
		t.Fatalf("%v %v", c, err)
	}
	now = now.Add(time.Minute)
	if _, err := th.GPU(); err == nil {
		t.Fatal("a stale file doesn't count (the sidecar stopped)")
	}
	if _, err := New(Config{}).GPU(); err == nil {
		t.Fatal("no file configured")
	}
}
