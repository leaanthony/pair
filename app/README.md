# PAIR Studio

A desktop app that makes and edits [PAIR](../README.md) files.

<img src="screenshot.jpg" alt="PAIR Studio with a file of dialogs open, the left half by day and the right half by night">

This is the window on Windows and Linux. On a Mac there is no bar behind the switch at
the top. The window's buttons are on the left, and the menu is at the top of the screen.

With no file open, the window is light or dark like your system, until you turn the
switch. A file opens in the mode that the window is in.

## Get it

The [latest release](https://github.com/leaanthony/pair/releases/latest) has it:

| For | Take |
| --- | --- |
| macOS 13 or later, on Apple silicon | `pair-studio-darwin-arm64.dmg` |
| Windows 10 or later | `pair-studio-windows-amd64.exe`, an installer |
| Debian 13, Ubuntu 24.04, or later | `pair-studio-linux-amd64.deb` |
| Fedora | `pair-studio-linux-amd64.rpm` |
| Another Linux, with glibc 2.39 or later | `pair-studio-linux-amd64.AppImage` |

On Windows and Linux, take `arm64` for a computer with an ARM processor.

The one for macOS is signed, and Apple has checked it. The one for Windows is not signed, so
the first time, Windows says that it protected your PC. Choose More info, then Run anyway.

The app draws on the graphics card. Where there is none, as in many virtual machines,
start it with `WAILS_FLUIDUI_SOFTWARE=1` in the environment.

## Updates

Once a day the app asks GitHub whether there is a newer release, and says so if there
is. **Update** downloads it and checks it against the release's checksums. **Restart**
then puts it in place. Turn the question off with Check Every Day, or ask yourself with
Check for Updates. Both are under Help, and on a Mac under PAIR Studio.

A `.deb` or `.rpm` is for your system to replace, so there the app only opens the page
with the release. It does the same where it may not write to the folder it is in.

Version 1.2.0 cannot do this yet, so install the next one by hand. On Windows it now
installs for you alone and asks for no administrator. The old one stays beside it:
uninstall that.

## What it does

- Makes a file from PNGs. Their names sort them out: `login.light.png` and
  `login.dark.png` become one image in two modes.
- Adds, replaces, renames, reorders and removes images and modes, with undo. Drop PNGs
  or folders on it, or choose PNGs. On a Mac, paste them, or a screenshot.
- Shows an image with its other mode as its reflection, side by side with it, or
  as only what differs from the image that it is stored as changes to.
- Says as you work how large the file is, and what each image adds to it.
- Sets how many images one may build on, and what happens to colour profiles.
- Exports one picture, or all of them, as PNGs.
- Compares every packed file with its pictures, pixel by pixel, before it saves.
- Asks before anything is lost: changes that are not saved, and a file that another
  program has written to since you opened it.

It does not paint. To change what is in a picture, edit the PNG and drop it on the
old one.

## Keys

| Key | Does |
| --- | --- |
| <kbd>↑</kbd> <kbd>↓</kbd> | Go to another image. With <kbd>Alt</kbd> (<kbd>⌥</kbd> on a Mac), move this one |
| <kbd>←</kbd> <kbd>→</kbd> | Go to another mode |
| <kbd>Space</kbd> | Turn the picture over to its other mode |
| <kbd>Return</kbd> | Rename the image |
| <kbd>Delete</kbd> | Remove the image, or the picture that has the focus |
| <kbd>F</kbd> | Show only the picture |
| <kbd>+</kbd> <kbd>−</kbd> <kbd>Esc</kbd> | Zoom in, zoom out, fit the window |

The menu has the rest. On Linux, <kbd>Space</kbd>, <kbd>F</kbd>, <kbd>+</kbd> and
<kbd>−</kbd> do nothing so far, as Wails gives an app no key there that types a
character. The menu has keys for the same things.

## Build

This needs Go 1.26. On Linux, add `-tags fluidui` to the `go` commands here.

    go run .                       # from this folder
    go run . ../web/dialogs.pair   # with a file, a folder of PNGs, or PNGs

For the app itself, and what installs it, use the command of the Wails in `go.mod`:

    go install github.com/wailsapp/wails/v3/cmd/wails3@v3.3.0-nightly.20261226
    wails3 build     # bin/PAIR Studio.app, or the program for your system
    wails3 package   # the disk image, the installer, or the packages for Linux

An AppImage can only be made on Linux, with GTK and WebKit installed. Wails leaves it
out when it can't make one.

[A workflow](../.github/workflows/studio.yml) makes them all when a release is
published, starts each one but the `.rpm`, and adds them to the release. A release that
another workflow made does not set it off, so have that workflow run this, or run it
yourself:

    gh workflow run studio.yml --ref v1.3.1 -f tag=v1.3.1

Then sign the files for the Mac, from the project's folder on a Mac that has the
certificate. [The script](../scripts/sign-mac.sh) also has Apple check them, and it does not
touch the latest release:

    scripts/sign-mac.sh v1.3.1

Copies that are out there update themselves from the `.zip` and `.AppImage` files and
`pair-studio-SHA256SUMS` of the latest release. They look for them by name. So make it the
latest when it has all its files, signed. Then put its version and their sizes in the
documentation:

    gh release edit v1.3.1 --latest
    go run scripts/downloads.go v1.3.1

A copy that you build has no version. It does not look for updates, and says so when
you ask it to.

With version 1.2.0, files have been made, changed, saved and exported on macOS 26,
Windows 11 and Ubuntu 24.04, by real keys, dialogs and drags. On Debian 13 and Fedora 44
it installs and opens files.

## Change it

`internal/document` is the file being edited, and knows nothing of the window. The
rest is the window, drawn on the GPU with FluidUI, the Go toolkit in Wails: `sky.go`
is the scene, `stage.go` the picture on it, `bar.go` the bar at the top, `strip.go` the
list, `inspector.go` the panel on the right, `commands.go` what a person can do,
`menus.go` the menu and the keys for that, and `update.go` how the app replaces itself.

    go test ./...                   # runs the whole app with no window
    (cd build && go run icons.go)   # draws the icons again

The tests draw with Pango, which comes with GTK on Linux. On macOS, run
`brew install pango`. On Windows, install it with MSYS2 and set `FLUIDUI_NATIVE_DIR` to
the folder with its DLLs. With `PAIR_STUDIO_LOOK` set to a folder, they leave pictures of
the window there.
