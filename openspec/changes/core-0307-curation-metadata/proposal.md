# Photos reads XMP/IPTC curation and dates files before falling back to mtime

CORE-0307 (DISC-PHOTOS-METADATA-BREADTH-1): a photo without EXIF is dated by its file mtime, and the caption and keywords a DAM (Lightroom, darktable, digiKam) or camera wrote into XMP or IPTC never reach the library. This change reads the `.xmp` sidecar, a video's QuickTime creation time, embedded JPEG XMP (APP1) and IPTC-IIM (APP13), and dates from camera filenames, with one documented precedence before mtime. Caption, keywords and rating land as declared `caption`, `keywords` and `rating` Media fields through `ImpliedMediaFields`, so Core's fixed local field contract and the wire are unchanged.

Non-goals: region (face) names, HEIC/PNG/WebP/TIFF embedded XMP, QuickTime location, Live Photo pairing (CORE-2987), and Core-side locking of local fields against later scrapes (a Core store change). Rollback: revert; no persisted format changes.
