# Installing Sept

[sept.chat](https://sept.chat) picks the file for your system. All of them are with the
[newest release](https://github.com/piheta/sept/releases/latest):

| System | File |
|--------|------|
| macOS 13 or later | [`sept-macos.dmg`](https://github.com/piheta/sept/releases/latest/download/sept-macos.dmg): open it and drag Sept to Applications |
| Windows 10 or later | [`sept-windows-amd64.exe`](https://github.com/piheta/sept/releases/latest/download/sept-windows-amd64.exe): put it where you want to keep it, as there is no installer |
| Windows on ARM | [`sept-windows-arm64.exe`](https://github.com/piheta/sept/releases/latest/download/sept-windows-arm64.exe) |
| Ubuntu 24.04, Debian 13 or later | [`sept-linux-amd64.deb`](https://github.com/piheta/sept/releases/latest/download/sept-linux-amd64.deb) |
| The same on ARM | [`sept-linux-arm64.deb`](https://github.com/piheta/sept/releases/latest/download/sept-linux-arm64.deb) |
| Other Linux with GTK 4 and WebKitGTK 6 | [`sept-linux-amd64.tar.gz`](https://github.com/piheta/sept/releases/latest/download/sept-linux-amd64.tar.gz) or [`sept-linux-arm64.tar.gz`](https://github.com/piheta/sept/releases/latest/download/sept-linux-arm64.tar.gz), which is only the program. It doesn't start on Ubuntu, which wants a profile for it that the `.deb` has |

**Windows** says the first time that it protected your PC, because Microsoft doesn't know
the makers of Sept. Click **More info**, then **Run anyway**.

**On Linux, calls don't work yet**, and neither do cameras and shared screens. The
system's web view, WebKitGTK, comes without what calls need. Everything else works.

## Updates

From then on, Sept keeps itself up to date. It looks for a new version every hour,
downloads it in the background and checks that we signed it. The new version starts the
next time you open Sept. If its window is closed and you aren't in a call, Sept restarts
by itself. Only the `.deb` has to be updated by hand.

Anyone can check that a file was built on GitHub from this repository, with `gh
attestation verify <file> --repo piheta/sept`. For the Mac that is
`sept-macos-unsigned.zip`, because the app is signed after GitHub built it.
