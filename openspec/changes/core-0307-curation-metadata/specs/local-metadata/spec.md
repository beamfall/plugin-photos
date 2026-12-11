## ADDED Requirements

### Requirement: Capture time follows a fixed precedence before mtime

The hook SHALL take the capture time from the first source that yields one: the `.xmp` sidecar (`<file>.xmp`, then `<stem>.xmp`), EXIF `DateTimeOriginal`, embedded XMP, IPTC, a camera filename pattern, then the file's modification time. `CaptureTimeSource` SHALL name the source used, and `CaptureTimeFromMtime` SHALL be true only for `mtime`.

#### Scenario: A stripped camera photo is dated from its filename

- **WHEN** `IMG_20240115_120000.jpg` carries no EXIF, XMP or IPTC
- **THEN** its capture date is 2024-01-15T12:00:00Z with source `filename`

#### Scenario: A sidecar date overrides the embedded date

- **WHEN** a photo has an EXIF capture time and a sidecar with a different `exif:DateTimeOriginal`
- **THEN** the sidecar's time is used with source `xmp-sidecar`

### Requirement: XMP and IPTC dates are read consistently

Within XMP the date SHALL be the first of `exif:DateTimeOriginal`, `photoshop:DateCreated` and `xmp:CreateDate`; IPTC SHALL combine `DateCreated` (2:55) and `TimeCreated` (2:60). A value without a zone SHALL be read as UTC wall-clock, like EXIF without an offset.

#### Scenario: A zoned XMP date keeps its offset

- **WHEN** a sidecar carries `exif:DateTimeOriginal="2023-07-04T18:30:00+02:00"` and an older `xmp:CreateDate`
- **THEN** the capture time is 2023-07-04T16:30:00Z with the +02:00 offset kept

### Requirement: Caption and keywords come from XMP and IPTC

The hook SHALL read the caption (`dc:description`, `x-default` first; IPTC 2:120) and keywords (`dc:subject`; IPTC 2:25) and emit them as the `caption` and `keywords` Media fields, keywords joined with `, `. Each field SHALL come whole from the first source that has it: sidecar, then embedded XMP, then IPTC.

#### Scenario: A sidecar's caption and keywords land on the Media

- **WHEN** `photo.jpg` has a `photo.xmp` sidecar with a description and three subject keywords
- **THEN** `media.caption` is the description and `media.keywords` lists the three keywords
