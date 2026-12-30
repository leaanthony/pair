# PAIR Studio

A desktop app that takes screenshots and short recordings of other apps, in light and dark,
and makes and edits [PAIR](../README.md) files.

<img src="screenshot.jpg" alt="PAIR Studio with a file of dialogs open, the left half by day and the right half by night">

This is the window on Windows and Linux. On a Mac there is no bar behind the switch at
the top. The window's buttons are on the left, and the menu is at the top of the screen.

With no file open, the window is light or dark like your system, until you turn the
switch. A file opens in the mode that the window is in.

## Take screenshots

Press <kbd>Ctrl</kbd> <kbd>Shift</kbd> <kbd>2</kbd> in any app, or <kbd>⇧</kbd> <kbd>⌘</kbd>
<kbd>2</kbd> on a Mac. A small bar opens at the foot of the screen, where you choose

- the window in front, an **Area** or the whole **Screen**,
- **Screenshot**, **Clip** or **Steps**, and
- **Light**, **Dark** or **Both**.

Press its button, or the same keys again, and Studio takes that. It takes the window in front
alone, without anything around it or over it. The bar says whose window that is, and goes along
when you bring up another one. **Screen** has everything on it but Studio's own bar and
messages.

For an **Area**, the screen stands still. Drag to draw the area, and drag its sides, its corners or
its middle to change it. It says how many pixels it has. Studio starts with the last one.

The bar is made of glass, and shows what is behind it. Over something dark it is dark, too. For
that, Studio looks at this part of the screen as long as the bar is there. If you have turned off
transparency in the settings of your system, the bar is plain.

The bar keeps what you chose, so the next time you press the same keys twice. <kbd>Esc</kbd>
closes it. It leaves the keyboard to your app, so the text cursor and the focus stay as they
are in the picture.

The picture goes into the file that is open, or into a new one.

For **Both**, Studio takes the picture, swaps the theme of your system, takes it again, and
swaps back. If a blinking cursor in the window is in the way, it waits up to a second and a half
for the moment when that is as it was. On a screen it waits until the apps have all changed.

You can also take the two one by one: many windows in light first, and then all of them in dark,
in any order. Studio finds the picture that shows the same thing, and the new one becomes its
other mode.

It also compares the two, and says whether anything besides the colours is different, such as
another tab that was chosen. **Show** marks where. Put that right and take it again: the picture
that lines up better takes that place. If the one before was of something else, it gets an image
of its own. Studio does not compare pictures of the screen like that, as a system can have
another picture behind the windows in the dark. It does compare an area that is all in one window.

To take something without the bar, give it keys of its own under Capture, Hotkeys.

Close the window, and Studio stays in the tray, or in the menu bar of a Mac. Its icon there
opens the bar too, and has Quit. Tick **Start at Login** to have it there whenever you log in.
Only an AppImage cannot do that.

## Record clips

A recording is a clip in a PAIR file. It has every pixel as it was, and only what changes
takes room: 4.5 seconds of typing into a calculator came to 5.2 KB. A fade, or a video in the
window, changes everything all the time, and makes a large file.

Choose **Clip**, and the bar becomes a small control with the time. There you pause the
recording, start again, or throw it away. Its red button ends it, and so do the same keys. A red
line goes around an **Area** for as long as a clip of that is made. Neither the control nor the line
is in the recording.

There are two ways to have a clip in light and dark:

- **Clip** in **Both**. You record it once, in the theme that you have. Studio swaps the theme for a
  moment before that, and again after it, to take one picture in both. From these it works out what
  the whole clip looks like in the other theme.
- **Steps** in **Both**. Each press of the keys takes the next step in both themes. Between them,
  take your time. Both are as they really were.

What was in neither of those two pictures, such as a menu that you opened in between, has guessed
colours in a **Clip**. The panel on the right shows them under **Guessed colours**. Press one that is
wrong, and change it: it is then right in the whole clip. You can do that until you close the file.

The window has a strip with the clip below the picture. Play it, or drag along it. Drag its ends to choose
a part, and then **Trim** to keep only that, or **Cut Out** to remove it. On the right you set
how often the clip plays and how long a frame lasts, and shorten the pauses.

Studio draws the pointer itself. **Remove the Pointer** takes it out again, until you close the
file.

A recording ends by itself after ten minutes, when it is too large for the memory, or when
the window gets another size.

## Let an agent record

An agent that can work your app, such as Claude Code with a browser, can also record it. It does
one thing in the app, Studio takes that in light and in dark, and then it does the next. So both
show the same in every picture, and no colour is a guess.

Choose **Agents** under Capture, and turn it on. **Copy Command** has what Claude Code needs: run
it once in a terminal. Any other agent that knows MCP takes the address. Then ask for what you
want, such as “record in light and dark how to add a contact”.

Studio only takes the pictures. For that it has three tools:

- **start** a clip of a window, by the name of its app.
- **step** takes the next picture, and comes back once there is one in each theme.
- **finish** puts the clip into Studio, where you look at it, trim it and save it.

Each step swaps the theme of your whole desktop and back, so leave the computer alone meanwhile.
The small control is there as for your own recordings. You can end it there at any time.

It is off until you turn it on. Only programs on your computer can reach it, and only with the
address, which has a secret in it. Keep that to yourself: whoever has it can take pictures of your
screen.

## Play a clip

A web page plays a clip like any other image of a PAIR file, and the `pair` command makes one
from PNGs. [The documentation](../docs/reference-implementation.md#clips) has both.

## What each system allows

- **macOS** asks you whether Studio may record the screen, and may ask again later. Studio
  only looks at it while the bar is there or something is taken, and macOS has a purple dot at the
  top of the screen then. **Area** and **Screen** need macOS 14, and so does the glass.
- **Windows** needs nothing. Windows 11 has a setting for it, **Screenshot borders** under
  Privacy & security. It is on unless you turn it off, and then the pictures have square corners.
  **Area** and **Screen** need Windows 10 version 2004, and so does the glass. Other programs that
  record or share the screen do not see the bar.
- **Linux with X11** needs nothing. Only GNOME lets Studio swap the theme. Elsewhere, swap it
  yourself between two screenshots. A clip has only one theme there. The small control would be
  in a recording of the screen, or of an area that has its place, so it is not there. Studio tells
  you which keys end the recording before it begins. The glass shows the screen as it was when
  the bar came.
- **Linux with Wayland** hides the windows of one app from another. Your desktop asks for each
  picture which window it may show, so there is no bar, and Studio cannot record. GNOME keeps a
  copy of each in your Screenshots folder. Hotkeys work only where the desktop offers them to
  apps, as GNOME 48 and KDE Plasma do, and you change them in its settings. Elsewhere, use the
  tray.
- **A Linux desktop without a tray**, like GNOME without an extension for that, has no place
  for Studio once its window is closed. There it ends then.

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

## If it crashes

`crash.txt` says where. It is beside the settings: in `%AppData%\PAIR Studio`, in
`~/Library/Application Support/PAIR Studio` on a Mac, and in `~/.config/PAIR Studio` on Linux.
Please attach it when you open an issue.

## What it does

- Takes pictures of other apps, and records them, in light and dark.
- Trims and cuts clips, and plays them.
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

With a clip, some do something else:

| Key | Does |
| --- | --- |
| <kbd>Space</kbd> | Play, or pause |
| <kbd>←</kbd> <kbd>→</kbd> | Go to another frame. With <kbd>Shift</kbd>, ten at a time |
| <kbd>I</kbd> <kbd>O</kbd> | Start the part, or end it, with this frame |
| <kbd>Home</kbd> <kbd>End</kbd> | Go to where the part starts, or ends |
| <kbd>Esc</kbd> | Choose the whole clip again |

The menu has the rest. On Linux, <kbd>Space</kbd>, <kbd>+</kbd>, <kbd>−</kbd> and letters do
nothing so far, as Wails gives an app no key there that types a character. The menu has the
same things.

## Build

This needs Go 1.26. On Linux, add `-tags fluidui` to the `go` commands here.

    go run .                       # from this folder
    go run . ../web/dialogs.pair   # with a file, a folder of PNGs, or PNGs

For the app itself, and what installs it, use the command of the Wails in `go.mod`:

    go install github.com/wailsapp/wails/v3/cmd/wails3@v3.3.0-nightly.20261228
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
you ask it to. It does not start at login either.

With version 1.2.0, files have been made, changed, saved and exported on macOS 26,
Windows 11 and Ubuntu 24.04, by real keys, dialogs and drags. On Debian 13 and Fedora 44
it installs and opens files.

## Change it

`internal/document` is the file being edited, and knows nothing of the window. The
rest is the window, drawn on the GPU with FluidUI, the Go toolkit in Wails: `sky.go`
is the scene, `stage.go` the picture on it, `bar.go` the bar at the top, `strip.go` the
list, `inspector.go` the panel on the right, `commands.go` what a person can do,
`menus.go` the menu and the keys for that, and `update.go` how the app replaces itself.

`camera_*.go` takes pictures of windows, for each system. `picker.go` is the bar where you choose
what to take, `backdrop.go` its glass, and `area.go` what covers the screen to draw an area.
`outline_*.go` is the line around an area. `shots.go` finds the image that a picture belongs to,
`record.go` makes clips, and `timeline.go` is the strip to cut them with. `keys.go` has the hotkeys, `tray.go` the icon, and `toast.go` the small
window that says what happened. `small.go` opens such windows, and `mouse_*.go` has them hear the
mouse while another app has the keys.
With `--tray`, the app starts without its window.

    go test ./...                   # runs the whole app with no window
    (cd build && go run icons.go)   # draws the icons again

The tests draw with Pango, which comes with GTK on Linux. On macOS, run
`brew install pango`. On Windows, install it with MSYS2 and set `FLUIDUI_NATIVE_DIR` to
the folder with its DLLs. With `PAIR_STUDIO_LOOK` set to a folder, they leave pictures of
the window there.

Three tests need a screen, so they only run when asked to. The first opens a window with known
colours, takes pictures of it, and swaps the theme of your system for a moment. The second uses the
whole app with the mouse and the keys of the computer, so leave them alone meanwhile. The third
opens browsers and other apps, takes each in light and in dark, and leaves the pictures in a
folder. GitHub keeps those of its computers with each run:

    PAIR_STUDIO_CAMERA=1 go test -run TestCamera -v .
    PAIR_STUDIO_CAMERA=1 go test -run TestReal -v .
    PAIR_STUDIO_APPS=/some/folder go test -run "TestApps$" -v .
