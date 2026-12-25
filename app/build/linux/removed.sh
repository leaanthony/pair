#!/bin/sh
# Takes back what installed.sh did. An update runs this too, and must not: rpm says 0
# when the last copy goes, and deb says so in words.
case "$1" in
0 | remove | purge)
	rm -f /usr/share/mime/packages/pair-studio.xml
	if command -v update-mime-database >/dev/null; then update-mime-database /usr/share/mime; fi
	if command -v update-desktop-database >/dev/null; then update-desktop-database -q /usr/share/applications; fi
	;;
esac
exit 0
