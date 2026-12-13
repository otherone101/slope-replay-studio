package main

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeImport(t *testing.T) {
	path := testBundle()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("local bundle unavailable")
	}
	t.Setenv("PATH", "")
	data, err := importScene(path)
	if err != nil {
		t.Fatal(err)
	}
	// Exact output of the former UnityPy importer, including the font,
	// material mips, vertex transforms, UVs and face indices.
	want := "245acea3bc6fa75c9ba791aa1a7a6a007daa4c0bbb3adde3ef6e8fca4b61c2f8"
	// Windows uses BC7 instead of BC1. This reference was checked with
	// an independent decoder across all six mip levels of every material.
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		want = "40b0734aaae22610e39dd9dd13d867c26d884887e538279d71114106f76c5077"
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != want {
		t.Fatal(got)
	}
}
func TestDiscoverScene(t *testing.T) {
	path := testBundle()
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Skip("local bundle unavailable")
	}
	t.Setenv("SLOPE_PLUS_BUNDLE", "")
	t.Setenv("PATH", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, "Downloads", "Slope Plus", "web", "Build")
	name := gameFile
	if strings.EqualFold(filepath.Ext(path), ".zip") {
		dir = filepath.Join(home, "Downloads")
		name = gameZip
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(home, "Downloads", gameFile)
	if err := os.WriteFile(bad, []byte("wrong build"), 0600); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(good, data, 0600); err != nil {
		t.Fatal(err)
	}
	result := discoverScene(filepath.Join(home, "missing"), "")
	if result.path != good || result.meshes == nil || result.err != nil {
		t.Fatal(result)
	}
	t.Setenv("SLOPE_PLUS_BUNDLE", bad)
	if override := discoverScene(good, ""); override.err == nil || override.path != bad {
		t.Fatal(override)
	}
}
func TestUnsupportedScene(t *testing.T) {
	path := filepath.Join(t.TempDir(), gameFile)
	if err := os.WriteFile(path, []byte("UnityWebData1.0\x00truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := importScene(path); err == nil {
		t.Fatal("accepted incomplete game data")
	}
}

func TestRejectOtherZip(t *testing.T) {
	file := filepath.Join(t.TempDir(), gameZip)
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	if _, err = z.Create("SlopePlus1.3.1/Slope Plus_Data/sharedassets0.assets"); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = importScene(file); err != wrongBuild {
		t.Fatalf("expected unsupported ZIP, got %v", err)
	}
}
