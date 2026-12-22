// Command dmg packs the Mac app into a disk image: a window in which people drag it
// to Applications.
package main

import (
	"flag"
	"log"
	"path/filepath"

	"github.com/leaanthony/dmg/dmg"
)

func main() {
	log.SetFlags(0)
	app := flag.String("app", "bin/Sept.app", "the app to pack")
	out := flag.String("out", "bin/Sept.dmg", "where the disk image goes")
	art := flag.String("art", "build/darwin", "the folder with the background and the disk's icon")
	flag.Parse()

	name := filepath.Base(*app)
	opts := dmg.DefaultOptions(*app, *out)
	// The disk has a name and an icon of its own. If it looked like the app, people
	// would open Sept from there, where it can't update itself.
	opts.VolumeName = "Install Sept"
	opts.VolumeIcon = filepath.Join(*art, "dmg-disk.icns")
	opts.Background = &dmg.BackgroundConfig{File: filepath.Join(*art, "dmg-background.png")}
	opts.Files[name] = *app
	opts.Icon.Size = 96
	opts.IconPositions = map[string]dmg.IconPosition{name: {X: 151, Y: 164}, "Applications": {X: 388, Y: 164}}
	if err := dmg.Build(opts); err != nil {
		log.Fatal(err)
	}
}
