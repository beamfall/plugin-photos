## Implementation
- [x] Fixture tests first: sidecar, embedded XMP, IPTC, filename and precedence.
- [x] `internal/xmp` and `internal/iptc` bounded parsers; JPEG segment scan shared with the EXIF reader.
- [x] Capture-time precedence (incl. QuickTime mvhd) and `CaptureTimeSource`; `caption`, `keywords` and `rating` Media fields.
- [x] Package tests, gofmt, vet, lint and strict specs.
