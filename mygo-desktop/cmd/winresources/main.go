package main

import (
	"image/png"
	"log"
	"os"
	"runtime"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: winresources mark.png version")
	}
	file, err := os.Open(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	mark, err := png.Decode(file)
	if err != nil {
		log.Fatal(err)
	}
	icon, err := winres.NewIconFromResizedImage(mark, []int{256, 128, 96, 64, 48, 40, 32, 24, 20, 16})
	if err != nil {
		log.Fatal(err)
	}
	var resources winres.ResourceSet
	if err := resources.SetIcon(winres.ID(1), icon); err != nil {
		log.Fatal(err)
	}
	var info version.Info
	for field, value := range map[string]string{
		version.ProductName:      "AgentNexus",
		version.FileDescription:  "AgentNexus Desktop",
		version.InternalName:     "AgentNexus",
		version.OriginalFilename: "AgentNexus.exe",
	} {
		if err := info.Set(version.LangDefault, field, value); err != nil {
			log.Fatal(err)
		}
	}
	info.SetFileVersion(os.Args[2])
	info.SetProductVersion(os.Args[2])
	resources.SetVersionInfo(info)
	if err := resources.WriteObject(os.Stdout, winres.Arch(runtime.GOARCH)); err != nil {
		log.Fatal(err)
	}
}
