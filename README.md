<p align="center">
  <img src=".github/brand/beamfall-logo.png" alt="Beamfall" width="96" height="96">
</p>

# Beamfall Photos

Beamfall Photos is the photo plugin for [Beamfall Core](https://github.com/beamfall/core). Point a Beamfall library at the folders you already keep, and Photos reads each
picture's own metadata to sort it by when it was taken, group it into albums, and label where it
was taken. It works offline, needs no configuration, and calls no outside service.

It is free and open source under [AGPL-3.0](LICENSE).

## Features

- Each folder becomes an Album, and the photos in it
  sort by the moment they were taken.
- Photos reads the EXIF capture time and keeps the time zone it
  was taken in, from the camera's offset tag or from the GPS clock. Albums shot across time zones
  still sort in the order they were taken. When a photo has no usable EXIF date, it falls back to the file's
  modification time and flags the time as inferred, so the photo stays in your library.
- GPS coordinates become a coarse place name such as
  "Paris, France", using a city table bundled with the plugin. Your locations are never sent to a
  geocoding service. Photos with no GPS data have no place.
- The EXIF reader handles JPEG and TIFF-based RAW formats (CR2, NEF,
  NRW, ARW, DNG, ORF, RW2, PEF, SRW, 3FR), Fujifilm RAF, and Canon CR3. It picks up capture time,
  camera make and model, pixel dimensions, orientation, and GPS.
- The home screen has All Photos, Albums, Places, On This Day, and Recently Added.
  The Places grid stays hidden when a library has no GPS data.
- Capture time, camera make, camera model, album, and place are all
  searchable, and you can filter by place.
- You can import album membership and order from a saved response of
  Immich's `GET /albums` API. Only album names and their photos are read; everything else in the
  file is ignored.
- Photos play as a slideshow, so Beamfall does not track a
  resume position for them.
- The EXIF reader is small and has no dependencies. It reads only a
  bounded slice of each file, never decodes pixels, and is fuzz tested. A damaged or unusual file
  produces empty metadata instead of an error.
- Labels are available in English and French.

## How it fits into Beamfall

Photos ships with [Beamfall Core](https://github.com/beamfall/core), the self-hosted media server
for the library you already own. You do not install it separately: Core loads it, and your photo
libraries use it.

The plugin is built on the [Beamfall plugin SDK](https://github.com/beamfall/plugin-sdk). Most of
it is declarative. `Bundle()` in [`bundle.go`](bundle.go) describes the Album and Place kinds, the
photo fields, the home layout, the Immich importer, and the EXIF scraper, and Core does the rest.
The only compiled code is the metadata extraction in [`local.go`](local.go), the EXIF reader in
[`internal/exif`](internal/exif), the offline geocoder in [`internal/geocode`](internal/geocode),
and the Immich importer in [`import_immich.go`](import_immich.go).

## Develop

You need Go (the version in [`go.mod`](go.mod)), Python 3, and
[golangci-lint](https://golangci-lint.run/).

```sh
go test ./...          # unit tests and the SDK conformance harness
script/gate.sh         # gofmt, go vet, tests with per-package coverage floors, golangci-lint
script/gate.sh race    # the test suite under the race detector
script/gate.sh fuzz    # a bounded fuzz run of the EXIF reader
```

[`conformance_test.go`](conformance_test.go) runs the SDK's `sdktest` conformance harness against
`Bundle()` and the extraction hook. CI runs the same checks on every pull request and every push to `main`; see
[`.github/workflows/conformance.yml`](.github/workflows/conformance.yml).

## Place data

The city table in [`internal/geocode/cities.go`](internal/geocode/cities.go) is generated from
[Natural Earth](https://www.naturalearthdata.com/) populated places (version 5.1.2, public domain), keeping
every place with a maximum population of at least 50,000. Do not edit it by hand. Regenerate it with
[`tools/geocode/gen_cities.py`](tools/geocode/gen_cities.py); the source archive, threshold, row count and
file digest are recorded in
[`internal/geocode/cities_provenance.json`](internal/geocode/cities_provenance.json), and a test fails
if they drift. See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## Contributing

Contributions need a signed Contributor License Agreement. See [CONTRIBUTING.md](CONTRIBUTING.md)
and [CLA.md](CLA.md).

## Security

Please report vulnerabilities privately. See [SECURITY.md](SECURITY.md).

## License

Beamfall Photos is licensed under the GNU Affero General Public License v3. See [LICENSE](LICENSE).
