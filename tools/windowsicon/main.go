package main

import (
	"bytes"
	"errors"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"github.com/vivaui/viva/tools/manifest"
	"github.com/vivaui/viva/tools/winpkg"
	"vivapad/internal/fileassociation"
)

func main() {
	config := flag.String("config", ".", "directory containing viva.toml")
	setup := flag.String("setup", "", "build the x64 NSIS installer from the supplied executable")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: windowsicon [-config directory] [-setup installer.exe] program.exe")
	}
	app, err := manifest.Load(*config)
	if err != nil {
		log.Fatal(err)
	}
	ico, _, err := winpkg.LoadIcon(app.Path(app.App.Icon))
	if err != nil {
		log.Fatal(err)
	}
	if *setup != "" {
		err = buildSetup(app, flag.Arg(0), *setup, ico)
	} else {
		err = embedIcons(app, flag.Arg(0), ico)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func embedIcons(app *manifest.Manifest, program string, ico []byte) error {
	exe, err := os.ReadFile(program)
	if err != nil {
		return err
	}
	resources, err := winres.LoadFromEXE(bytes.NewReader(exe))
	if err != nil && !errors.Is(err, winres.ErrNoResources) {
		return err
	}
	icon, err := winres.LoadICO(bytes.NewReader(ico))
	if err != nil {
		return err
	}
	if err := resources.SetIcon(winres.ID(1), icon); err != nil {
		return err
	}
	for _, kind := range fileassociation.DocumentIcons {
		icon, err := renderDocumentIcon(kind)
		if err != nil {
			return err
		}
		if err := resources.SetIcon(winres.ID(kind.ID), icon); err != nil {
			return err
		}
	}
	var info version.Info
	for _, field := range [][2]string{
		{version.FileDescription, app.App.Name},
		{version.ProductName, app.App.Name},
		{version.CompanyName, app.Windows.Publisher},
		{version.OriginalFilename, filepath.Base(program)},
	} {
		if err := info.Set(version.LangDefault, field[0], field[1]); err != nil {
			return err
		}
	}
	info.SetFileVersion(app.App.Version)
	info.SetProductVersion(app.App.Version)
	resources.SetVersionInfo(info)

	var output bytes.Buffer
	if err := resources.WriteToEXE(&output, bytes.NewReader(exe)); err != nil {
		return err
	}
	return os.WriteFile(program, output.Bytes(), 0o755)
}
