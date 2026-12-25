#!/bin/sh
# Tells the system what a .pair file is, which Wails leaves out of a deb or rpm.
mkdir -p /usr/share/mime/packages
cat > /usr/share/mime/packages/pair-studio.xml <<'XML'
<?xml version="1.0" encoding="UTF-8"?>
<mime-info xmlns="http://www.freedesktop.org/standards/shared-mime-info">
  <mime-type type="image/x-pair">
    <comment>PAIR image</comment>
    <icon name="pair-studio"/>
    <glob pattern="*.pair"/>
  </mime-type>
</mime-info>
XML
if command -v update-mime-database >/dev/null; then update-mime-database /usr/share/mime; fi
if command -v update-desktop-database >/dev/null; then update-desktop-database -q /usr/share/applications; fi
exit 0
