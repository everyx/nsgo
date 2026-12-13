package vt

import (
	"bytes"
	"strconv"
)

// Kitty graphics a=q probes: the library validates a probe by loading
// its image whole, then discarding it, so a probe with a dummy payload --
// the form programs use to ask whether graphics work at all -- always
// fails, though the image it declares could be stored and a real
// transmission would succeed. The terminal therefore observes probes
// itself and answers for the declared image: OK when it could be stored
// (its payload aside), a failure when it could not. The library's own
// reply is rewritten only on this path; everything else, such as a
// feature query (e=), a suppressed reply (q=1, q=2) and a chunked probe
// (m=), stays the library's.

// probeDecision is what the observer promises for one a=q probe.
type probeDecision struct {
	id     uint32
	ok     bool
	reason probeReason
}

type probeReason int

const (
	probeStoreable probeReason = iota
	probeTooLarge              // dimensions beyond the library's or the limit's
	probeMedium                // a transmission medium not enabled
)

func (r probeReason) message() string {
	if r == probeTooLarge {
		return "EINVAL: dimensions too large"
	}
	return "EINVAL: unsupported medium"
}

// The observer's states across Writes: PTY reads split sequences at
// arbitrary bytes and carry several at once, so the state lives on the
// Terminal and only the escape structure is tracked.
const (
	scanGround = iota
	scanEsc
	scanCSI
	scanOSC
	scanString // a DCS, SOS, PM or non-graphics APC string, to its ST
	scanAPC    // after ESC _, before the G that starts a graphics sequence
	scanCtrl   // a graphics sequence's control data, to ';' or ST
	scanPayload
	scanStringEsc // ESC inside a string, awaiting the '\' of its ST
)

const maxProbeControl = 4096

func (t *Terminal) resetProbes() {
	t.scan, t.scanCtrl, t.scanAbandoned, t.scanKittyCtrl, t.probes = scanGround, nil, false, false, nil
}

// observeProbes scans p for graphics probes and queues a decision for
// each. It never modifies p.
func (t *Terminal) observeProbes(p []byte) {
	for _, b := range p {
		t.observe(b)
	}
}

func (t *Terminal) observe(b byte) {
	abort := b == 0x18 || b == 0x1a // CAN, SUB end a sequence
	switch t.scan {
	case scanGround:
		if b == 0x1b {
			t.scan = scanEsc
		}
	case scanEsc:
		t.scan = afterEsc(b)
	case scanCSI:
		switch {
		case abort, b == 0x1b:
			t.scan = scanGround
			if b == 0x1b {
				t.scan = scanEsc
			}
		case b >= 0x40 && b <= 0x7e:
			t.scan = scanGround
		}
	case scanOSC:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x07:
			t.scan = scanGround
		case b == 0x1b:
			t.scanKittyCtrl = false
			t.scan = scanStringEsc
		}
	case scanString:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b:
			t.scanKittyCtrl = false
			t.scan = scanStringEsc
		}
	case scanAPC:
		switch {
		case abort:
			t.scan = scanGround
		case b == 'G':
			t.scan, t.scanCtrl, t.scanAbandoned = scanCtrl, t.scanCtrl[:0], false
		case b == 0x1b:
			t.scanKittyCtrl = false
			t.scan = scanStringEsc
		default:
			t.scan = scanString
		}
	case scanCtrl:
		switch {
		case abort:
			t.scan = scanGround
		case b == ';':
			if !t.scanAbandoned {
				t.decideProbe(t.scanCtrl)
			}
			t.scan = scanPayload
		case b == 0x1b:
			t.scanKittyCtrl = true
			t.scan = scanStringEsc
		case t.scanAbandoned:
			// Beyond the cap: tracked no further, but the sequence
			// still has to be consumed to its ST.
		case len(t.scanCtrl) >= maxProbeControl:
			t.scanAbandoned, t.scanCtrl = true, nil
		default:
			t.scanCtrl = append(t.scanCtrl, b)
		}
	case scanPayload:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b:
			t.scanKittyCtrl = false
			t.scan = scanStringEsc
		}
	case scanStringEsc:
		kitty := t.scanKittyCtrl
		t.scanKittyCtrl = false
		if b == '\\' {
			if kitty && !t.scanAbandoned {
				t.decideProbe(t.scanCtrl)
			}
			t.scan = scanGround
		} else {
			// The string was aborted, and this byte begins what
			// follows the ESC.
			t.scan = afterEsc(b)
		}
	}
}

// afterEsc is the state the byte after an ESC in ground state starts.
func afterEsc(b byte) int {
	switch b {
	case '[':
		return scanCSI
	case ']':
		return scanOSC
	case 'P', 'X', '^':
		return scanString
	case '_':
		return scanAPC
	case 0x1b:
		return scanEsc
	default:
		return scanGround
	}
}

// controlValues splits graphics control data into its key=value pairs.
func controlValues(ctrl []byte) (values map[byte]string, ok bool) {
	values = map[byte]string{}
	for pair := range bytes.SplitSeq(ctrl, []byte(",")) {
		k, v, found := bytes.Cut(pair, []byte("="))
		if len(k) != 1 || !found {
			continue
		}
		values[k[0]] = string(v)
	}
	return values, true
}

func controlUint(values map[byte]string, key byte) (n uint64, present, parsed bool) {
	v, present := values[key]
	if !present {
		return 0, false, false
	}
	n, err := strconv.ParseUint(v, 10, 64)
	return n, true, err == nil
}

// decideProbe queues the answer a probe's declared image earns, when the
// probe is one this layer answers at all.
func (t *Terminal) decideProbe(ctrl []byte) {
	values, _ := controlValues(ctrl)
	if values['a'] != "q" {
		return
	}
	if _, has := values['e']; has {
		return // a feature query: not a storeability probe
	}
	for _, key := range []byte{'q', 'm'} {
		if n, present, parsed := controlUint(values, key); present && (!parsed || n != 0) {
			return // suppression and chunking stay the library's
		}
	}
	id, present, parsed := controlUint(values, 'i')
	if !present || !parsed || id == 0 || id > 0xffffffff {
		return
	}
	// Bytes per pixel of the declared format. A format the library
	// lacks (indexed 8 and 16, or anything else) keeps the library's
	// own refusal rather than a promise it could not keep.
	bpp := uint64(4)
	if f, present, parsed := controlUint(values, 'f'); present {
		if !parsed {
			return
		}
		switch f {
		case 0, 32, 100: // RGBA, RGBA, PNG (decoded to RGBA)
		case 24:
			bpp = 3
		default:
			return
		}
	}
	medium := true
	switch values['t'] {
	case "", "d":
	case "f":
		medium = t.mediumFile
	case "t":
		medium = t.mediumTemp
	case "s":
		medium = t.mediumShared
	default:
		medium = false
	}
	d := probeDecision{id: uint32(id), ok: true, reason: probeStoreable}
	if t.imageLimit == 0 {
		// With storage disabled the library answers no probe at all,
		// which already refuses it; a queued decision would outlive
		// its reply and could rewrite a later one for the same id.
		return
	}
	switch {
	case !medium:
		d.ok, d.reason = false, probeMedium
	default:
		// Only dimensions declared together bound the size. With
		// one absent, a PNG's dimensions come from its payload,
		// which a probe's is not validated; the size the library
		// would store is then the payload's to claim when a real
		// image arrives, and a bare probe asks only whether
		// storage exists.
		s, sPresent, sParsed := controlUint(values, 's')
		v, vPresent, vParsed := controlUint(values, 'v')
		if (sPresent && !sParsed) || (vPresent && !vParsed) {
			return
		}
		if sPresent && vPresent {
			size := int64(s) * int64(v) * int64(bpp)
			if s == 0 || v == 0 || s > maxImageSide || v > maxImageSide ||
				size > int64(t.imageLimit) || size > maxImageBytes {
				d.ok, d.reason = false, probeTooLarge
			}
		}
	}
	t.probes = append(t.probes, d)
}

// rewriteProbeReply answers a queued probe instead of the library, when
// the library's answer disagrees with what the declared image earns.
// p is a reply the library wrote, valid only for this call; a rewritten
// reply is a fresh slice. Anything but exactly one graphics reply, and
// a reply no queued probe matches, passes unchanged.
func (t *Terminal) rewriteProbeReply(p []byte) []byte {
	if len(t.probes) == 0 || len(p) < 6 ||
		!bytes.HasPrefix(p, []byte("\x1b_G")) || !bytes.HasSuffix(p, []byte("\x1b\\")) ||
		bytes.Count(p, []byte("\x1b_G")) != 1 {
		return p
	}
	semi := bytes.IndexByte(p, ';')
	if semi < 0 {
		return p
	}
	msg := p[semi+1 : len(p)-2]
	if bytes.IndexByte(msg, 0x1b) >= 0 {
		return p
	}
	values, _ := controlValues(p[3:semi])
	id, present, parsed := controlUint(values, 'i')
	if !present || !parsed || id > 0xffffffff {
		return p
	}
	// Discard decisions whose reply never came or was answered by a
	// different path: the queue heals at the next matching reply.
	for len(t.probes) > 0 && t.probes[0].id != uint32(id) {
		t.probes = t.probes[1:]
	}
	if len(t.probes) == 0 {
		t.probes = nil
		return p
	}
	d := t.probes[0]
	t.probes = t.probes[1:]
	if len(t.probes) == 0 {
		t.probes = nil
	}
	switch {
	case d.ok && string(msg) != "OK":
		return concatReply(p[:semi+1], "OK")
	case !d.ok && string(msg) == "OK":
		return concatReply(p[:semi+1], d.reason.message())
	default:
		return p
	}
}

func concatReply(prefix []byte, msg string) []byte {
	out := make([]byte, 0, len(prefix)+len(msg)+2)
	out = append(out, prefix...)
	out = append(out, msg...)
	return append(out, "\x1b\\"...)
}
