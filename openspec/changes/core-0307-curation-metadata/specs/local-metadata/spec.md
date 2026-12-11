## ADDED Requirements

### Requirement: Capture time follows a fixed precedence before mtime

The hook SHALL take the capture time from the first source that yields one, in this order: the `.xmp` sidecar (`<file>.xmp`, then `<stem>.xmp`), EXIF `DateTimeOriginal`, embedded XMP, IPTC `DateCreated`/`TimeCreated`, a camera filename pattern, and last the file's modification time. Within XMP the order is `exif:DateTimeOriginal`, `photoshop:DateCreated`, `xmp:CreateDate`. A value without a zone is read as UTC wall-clock, like EXIF without an offset. `CaptureTimeSource` SHALL name the source used (`xmp-sidecar`, `exif`, `xmp`, `iptc`, `filename`, `mtime`), and `CaptureTimeFromMtime` SHALL stay true only for `mtime`.

#### Scenario: A stripped camera photo is dated from its filename

- **WHEN** `IMG_20240115_120000.jpg` carries no EXIF, XMP or IPTC
- **THEN** its capture date is 2024-01-15T12:00:00Z with source `filename`

#### Scenario: A sidecar date overrides the embedded date

- **WHEN** a photo has an EXIF capture time and a sidecar with a different `exif:DateTimeOriginal`
- **THEN** the sidecar's time is used with source `xmp-sidecar`

### Requirement: Caption and keywords come from XMP and IPTC

The hook SHALL read the caption (`dc:description`, `x-default` first; IPTC 2:120) and keywords (`dc:subject`; IPTC 2:25) and emit them as the `caption` and `keywords` Media fields, keywords joined with `, `. Each field SHALL come whole from the first source that has it: sidecar, then embedded XMP, then IPTC.

#### Scenario: A sidecar's caption and keywords land on the Media

- **WHEN** `photo.jpg` has a `photo.xmp` sidecar with a description and three subject keywords
- **THEN** `media.caption` is the description and `media.keywords` lists the three keywords
