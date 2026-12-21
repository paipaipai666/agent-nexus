package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"testing"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func TestWindowsDesktopResources(t *testing.T) {
	path := os.Getenv("AGENTNEXUS_TEST_EXE")
	if path == "" {
		t.Skip("set AGENTNEXUS_TEST_EXE to a built Windows desktop executable")
	}
	exe, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer exe.Close()
	resources, err := winres.LoadFromEXE(exe)
	if err != nil {
		t.Fatal(err)
	}
	icon, err := resources.GetIcon(winres.ID(1))
	if err != nil {
		t.Fatalf("missing MyGo window icon at resource ID 1: %v", err)
	}
	mark, err := os.Open("../desktop/public/agentnexus-mark.png")
	if err != nil {
		t.Fatal(err)
	}
	defer mark.Close()
	image, err := png.Decode(mark)
	if err != nil {
		t.Fatal(err)
	}
	want, err := winres.NewIconFromResizedImage(image, []int{256, 128, 96, 64, 48, 40, 32, 24, 20, 16})
	if err != nil {
		t.Fatal(err)
	}
	var actual, expected bytes.Buffer
	if err := icon.SaveICO(&actual); err != nil {
		t.Fatal(err)
	}
	if err := want.SaveICO(&expected); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual.Bytes(), expected.Bytes()) {
		t.Fatal("Windows icon images or sizes differ from the AgentNexus mark")
	}
	data, err := os.ReadFile("../desktop/package.json")
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct{ Version string }
	if err := json.Unmarshal(data, &pkg); err != nil {
		t.Fatal(err)
	}
	info, err := version.FromBytes(resources.Get(winres.RT_VERSION, winres.ID(1), version.LangDefault))
	if err != nil {
		t.Fatal(err)
	}
	fields := info.Table()[version.LangDefault]
	if fields == nil || (*fields)[version.ProductName] != "AgentNexus" || (*fields)[version.OriginalFilename] != "AgentNexus.exe" || (*fields)[version.ProductVersion] != pkg.Version || (*fields)[version.FileVersion] != pkg.Version {
		t.Fatalf("expected AgentNexus.exe %s, got %v", pkg.Version, fields)
	}
}
