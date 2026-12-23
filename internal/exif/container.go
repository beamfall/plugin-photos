package exif

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
)

// maxContainerMetadataBytes bounds how much of a RAW container is read. Every
// supported RAW keeps its metadata TIFF, embedded-JPEG Exif segment or Canon
// metadata box near the start of the file; a structure pointing past this
// prefix degrades to zero metadata instead of reading a 50 MB sensor dump.
const maxContainerMetadataBytes = 1 << 20

// maxContainerChunks bounds how many chunks a streaming container scan (PNG,
// WebP) will inspect before giving up.
const maxContainerChunks = 4096

// signatureBytes is how much of the stream is peeked to pick a container.
const signatureBytes = 16

// containerFormat pairs a signature test on the stream's first bytes with the
// parser for that container's bounded prefix.
type containerFormat struct {
	matches func(head []byte) bool
	parse   func(prefix []byte) Metadata
}

// containerFormats is the container dispatch table. A stream matching none of them
// (JPEG or anything else) takes the JPEG marker scan. PNG, WebP, and HEIF are
// dispatched ahead of this table because they stream or seek past pixel data.
var containerFormats = []containerFormat{
	{matches: isTIFFContainer, parse: parseExif},
	{matches: isRAF, parse: parseRAF},
	{matches: isCR3, parse: parseCR3},
	{matches: isHEIF, parse: parseHEIF},
}

var pngMagic = []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}

func isPNG(head []byte) bool {
	return bytes.HasPrefix(head, pngMagic)
}

func isWebP(head []byte) bool {
	return len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP"
}

var errChunkTooLarge = errors.New("exif: container chunk exceeds metadata bound")

func readChunkPayload(ctx context.Context, cr io.Reader, size uint32) ([]byte, error) {
	if size > maxContainerMetadataBytes {
		return nil, errChunkTooLarge
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(cr, payload); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	return payload, nil
}

func skipChunkBytes(ctx context.Context, r io.Reader, n int64) error {
	if n <= 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s, ok := r.(io.Seeker); ok {
		if _, err := s.Seek(n, io.SeekCurrent); err == nil {
			return nil
		}
	}
	if _, err := io.CopyN(io.Discard, ctxReader{ctx: ctx, r: r}, n); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return err
	}
	return nil
}

func seekerOrStream(r io.Reader, head []byte, stream io.Reader) io.Reader {
	if rs, ok := r.(io.ReadSeeker); ok {
		if _, err := rs.Seek(-int64(len(head)), io.SeekCurrent); err == nil {
			return rs
		}
	}
	return stream
}

// readPNG scans a PNG stream's chunks for an eXIf chunk and parses its TIFF
// payload. An eXIf chunk placed after IDAT is still found without buffering
// the image data. Truncated, oversized, or EXIF-less PNGs yield zero metadata.
func readPNG(ctx context.Context, r io.Reader) (Metadata, error) {
	cr := ctxReader{ctx: ctx, r: r}
	var sig [8]byte
	if _, err := io.ReadFull(cr, sig[:]); err != nil {
		return Metadata{}, ctx.Err()
	}
	var hdr [8]byte
	for range maxContainerChunks {
		if err := ctx.Err(); err != nil {
			return Metadata{}, err
		}
		if _, err := io.ReadFull(cr, hdr[:]); err != nil {
			return Metadata{}, ctx.Err()
		}
		length := binary.BigEndian.Uint32(hdr[:4])
		kind := string(hdr[4:8])
		if kind == "IEND" {
			return Metadata{}, nil
		}
		if kind == "eXIf" {
			payload, err := readChunkPayload(ctx, cr, length)
			if err != nil {
				return Metadata{}, ctx.Err()
			}
			return parseExif(bytes.TrimPrefix(payload, exifIdentifier)), nil
		}
		if err := skipChunkBytes(ctx, r, int64(length)+4); err != nil {
			return Metadata{}, ctx.Err()
		}
	}
	return Metadata{}, nil
}

// readWebP scans a WebP RIFF stream's chunks for an EXIF chunk and parses its
// TIFF payload. Per the WebP container spec, EXIF chunks normally appear after
// the image bitstream, so non-EXIF chunks are skipped without buffering.
func readWebP(ctx context.Context, r io.Reader) (Metadata, error) {
	cr := ctxReader{ctx: ctx, r: r}
	var hdr [12]byte
	if _, err := io.ReadFull(cr, hdr[:]); err != nil {
		return Metadata{}, ctx.Err()
	}
	riffSize := binary.LittleEndian.Uint32(hdr[4:8])
	if riffSize < 4 {
		return Metadata{}, nil
	}
	remaining := int64(riffSize) - 4
	var ch [8]byte
	for range maxContainerChunks {
		if err := ctx.Err(); err != nil {
			return Metadata{}, err
		}
		if remaining < 8 {
			return Metadata{}, nil
		}
		if _, err := io.ReadFull(cr, ch[:]); err != nil {
			return Metadata{}, ctx.Err()
		}
		remaining -= 8
		kind := string(ch[:4])
		size := binary.LittleEndian.Uint32(ch[4:8])
		padded := int64(size) + int64(size&1)
		if padded > remaining {
			return Metadata{}, nil
		}
		remaining -= padded
		if kind == "EXIF" {
			payload, err := readChunkPayload(ctx, cr, size)
			if err != nil {
				return Metadata{}, ctx.Err()
			}
			return parseExif(bytes.TrimPrefix(payload, exifIdentifier)), nil
		}
		if err := skipChunkBytes(ctx, r, padded); err != nil {
			return Metadata{}, ctx.Err()
		}
	}
	return Metadata{}, nil
}

// peekSignature reads the stream's first bytes and returns them with a reader
// that replays them ahead of the rest of the stream.
// A stream shorter than the signature is not an error (it simply matches no
// container); any other read failure is returned.
func peekSignature(r io.Reader) (head []byte, stream io.Reader, err error) {
	buf := make([]byte, signatureBytes)
	n, err := io.ReadFull(r, buf)
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = nil
	}
	head = buf[:n]
	return head, io.MultiReader(bytes.NewReader(head), r), err
}

// containerParser returns the parser for the RAW container head opens, or nil.
func containerParser(head []byte) func([]byte) Metadata {
	for _, format := range containerFormats {
		if format.matches(head) {
			return format.parse
		}
	}
	return nil
}

// ctxReader fails reads once its context is done, so a long container read
// observes cancellation between chunks.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// readContainer parses a bounded prefix of a RAW container. A cancelled
// context aborts the read; any other read failure degrades to zero metadata,
// like a JPEG with no readable Exif segment.
func readContainer(ctx context.Context, r io.Reader, parse func([]byte) Metadata) (Metadata, error) {
	prefix, err := io.ReadAll(io.LimitReader(ctxReader{ctx: ctx, r: r}, maxContainerMetadataBytes))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Metadata{}, ctxErr
		}
		return Metadata{}, nil
	}
	return parse(prefix), nil
}

// isTIFFContainer matches a TIFF header, which CR2, NEF, NRW, ARW, DNG, ORF,
// RW2, PEF, SRW and 3FR files all open with.
func isTIFFContainer(head []byte) bool {
	_, _, ok := tiffHeader(head)
	return ok
}

// rafMagic opens every Fujifilm RAF file.
var rafMagic = []byte("FUJIFILMCCD-RAW ")

func isRAF(head []byte) bool {
	return bytes.HasPrefix(head, rafMagic)
}

// cr3Signature is the ISOBMFF ftyp box type plus the Canon "crx " brand at
// bytes 4..12 of a CR3.
const cr3Signature = "ftypcrx "

func isCR3(head []byte) bool {
	return len(head) >= 12 && string(head[4:12]) == cr3Signature
}

const (
	rafJPEGOffsetAt = 84 // big-endian offset of the embedded JPEG
	rafHeaderLen    = 92 // through the embedded JPEG's length field
)

// parseRAF reads the Exif segment of the JPEG a Fujifilm RAF embeds; the RAF
// header itself carries no orientation or capture time.
func parseRAF(prefix []byte) Metadata {
	if len(prefix) < rafHeaderLen {
		return Metadata{}
	}
	offset := binary.BigEndian.Uint32(prefix[rafJPEGOffsetAt:])
	if uint64(offset) >= uint64(len(prefix)) {
		return Metadata{}
	}
	payload, err := jpegExifSegment(bytes.NewReader(prefix[offset:]))
	if err != nil {
		return Metadata{}
	}
	return parseExif(payload)
}

// canonMetadataUUID is the uuid box type inside a CR3's moov that holds the
// CMT1..CMT4 metadata boxes.
var canonMetadataUUID = []byte{
	0x85, 0xc0, 0xb6, 0x87, 0x82, 0x0f, 0x11, 0xe0,
	0x81, 0x11, 0xf4, 0xce, 0x46, 0x2b, 0x6a, 0x48,
}

// parseCR3 reads a Canon CR3's metadata boxes, each a complete TIFF structure:
// CMT1 holds IFD0 (camera, orientation), CMT2 the Exif IFD (capture time) and
// CMT4 the GPS IFD. CMT3 is the maker note and is not read.
func parseCR3(prefix []byte) Metadata {
	moov := isoChild(prefix, "moov")
	canon := canonMetadataBox(moov)
	var md Metadata
	walkTIFF(isoChild(canon, "CMT1"), &md)
	walkTIFF(isoChild(canon, "CMT2"), &md)
	walkGPSTIFF(isoChild(canon, "CMT4"), &md)
	return md
}

// walkGPSTIFF reads a TIFF structure whose IFD0 is a GPS IFD.
func walkGPSTIFF(tiff []byte, md *Metadata) {
	bo, ifd0, ok := tiffHeader(tiff)
	if !ok {
		return
	}
	readGPSIFD(tiff, bo, ifd0, md)
}

// canonMetadataBox returns the children of moov's Canon metadata uuid box.
func canonMetadataBox(moov []byte) []byte {
	box, ok := isoFind(moov, func(box isoEntry) bool {
		return box.kind == "uuid" && bytes.HasPrefix(box.body, canonMetadataUUID)
	})
	if !ok {
		return nil
	}
	return box.body[len(canonMetadataUUID):]
}

// isoChild returns the body of the first box of the given type in buf.
func isoChild(buf []byte, kind string) []byte {
	box, _ := isoFind(buf, func(box isoEntry) bool { return box.kind == kind })
	return box.body
}

// isoEntry is one ISOBMFF box: its four-character type and its body.
type isoEntry struct {
	kind string
	body []byte
}

// isoFind walks buf's top-level boxes and returns the first one match accepts,
// stopping there or at the first malformed header.
func isoFind(buf []byte, match func(isoEntry) bool) (isoEntry, bool) {
	for {
		kind, end, header, ok := isoBoxHeader(buf)
		if !ok {
			return isoEntry{}, false
		}
		box := isoEntry{kind: kind, body: buf[header:end]}
		if match(box) {
			return box, true
		}
		buf = buf[end:]
	}
}

// isoBoxHeader decodes the box header at the start of buf: its type, where the
// box ends within buf and the header length. A box running past buf (past the
// bounded prefix) is clamped to it; a size smaller than its own header is
// malformed.
func isoBoxHeader(buf []byte) (kind string, end, header int, ok bool) {
	if len(buf) < 8 {
		return "", 0, 0, false
	}
	size, header := isoBoxSize(buf)
	if size < uint64(header) {
		return "", 0, 0, false
	}
	end = int(min(size, uint64(len(buf))))
	return string(buf[4:8]), end, header, true
}

// isoBoxSize reads a box's declared size: 0 means the box runs to the end of
// the file, 1 means a 64-bit size follows the type.
func isoBoxSize(buf []byte) (size uint64, header int) {
	size = uint64(binary.BigEndian.Uint32(buf[:4]))
	switch {
	case size == 0:
		return uint64(len(buf)), 8
	case size == 1 && len(buf) >= 16:
		return binary.BigEndian.Uint64(buf[8:16]), 16
	}
	return size, 8
}
