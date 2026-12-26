# Product display brand

The checked-in manifest supplies the name, short name, description, compact wordmark and PNG icons. To prepare a new brand, copy `brand.json` and its `assets` directory, then change the copy. Supply non-interlaced 8-bit RGB or RGBA PNGs at 192 and 512 pixels. Icon paths are relative to and contained by the input manifest directory.

```sh
task brand:apply -- --manifest /path/to/brand.json
task brand:check
```

Apply validates the input and stages the outputs before replacement. It installs the supplied manifest and icons into `branding/` as the new source and updates the owned web, desktop and CLI resources. Run `task build:desktop` or the normal product build to package the change. A Linux installer can place the generated `karta.desktop` and `karta.png` in the standard desktop-entry and icon locations. The existing launch command and icon lookup key remain stable.

The command is offline and repeatable. `task brand:check` uses the committed manifest and reports differences without writing. Executable and package identifiers, the service worker cache key, `~/.zbot`, credential namespaces and API or catalog IDs remain stable. Existing installs pick up the public name after installing or loading the rebuilt app. Browser and OS shell caches may refresh independently.
