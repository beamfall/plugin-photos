# Photos reads XMP/IPTC curation and dates files before falling back to mtime

CORE-0307 (DISC-PHOTOS-METADATA-BREADTH-1): a photo without EXIF is dated by its file mtime, and the caption and keywords a DAM (Lightroom, darktable, digiKam) or camera wrote into XMP or IPTC never reach the library. This change reads the `.xmp` sidecar, embedded JPEG XMP (APP1) and IPTC-IIM (APP13), and dates from camera filenames, with one documented precedence before mtime. Caption and keywords land as declared `caption` and `keywords` Media fields through `ImpliedMediaFields`, so Core's fixed local field contract and the wire are unchanged.

Non-goals (left on CORE-0307 / CORE-2987): rating and region names, HEIC/PNG/WebP/TIFF embedded XMP, QuickTime creation time, Live Photo pairing, and Core-side locking against later scrapes. Rollback: revert; no persisted format changes.
