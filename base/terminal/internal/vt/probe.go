package vt

import (
	"bytes"
	"strconv"
	"unsafe"
)

// Kitty graphics a=q probes: the library validates a probe by loading
// its image whole, then discarding it, so a probe with a dummy payload --
// the form programs use to ask whether graphics work at all -- always
// fails, though the image it declares could be stored and a real
// transmission would succeed. The terminal therefore observes probes
// itself and answers for the declared image: OK when it could be stored
// (its payload aside), a failure when it could not. The library's own
// reply is rewritten only while feeding the byte that ends that probe;
// everything else, such as a feature query (e=), a suppressed reply
// (q=1, q=2), a chunked probe (m=) and non-probe commands, stays the
// library's.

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
	scanEscIntermediate
	scanCSI
	scanOSC
	scanString // a DCS, SOS, PM or non-graphics APC string, to its ST
	scanAPC    // after ESC _, before the G that starts a graphics sequence
	scanCtrl   // a graphics sequence's control data, to ';' or ST
	scanPayload
)

const maxProbeControl = 4096

func (t *Terminal) resetProbes() {
	t.scan, t.scanCtrl, t.scanAbandoned, t.activeProbe = scanGround, nil, false, nil
}

// writeVT feeds p to libghostty-vt while observing Kitty graphics a=q
// probes. When a handled probe ends (at the ESC or 8-bit ST byte that
// triggers Ghostty's apc_end), bytes before it are fed with activeProbe
// nil, then that single byte is fed with activeProbe set so only that
// probe's reply can be rewritten. It never modifies p.
func (t *Terminal) writeVT(p []byte) {
	if t.effects.WritePTY == nil {
		t.vtWrite(p)
		return
	}
	flushed := 0
	for i := 0; i < len(p); {
		if t.scan == scanGround {
			j := bytes.IndexByte(p[i:], 0x1b)
			if j < 0 {
				break
			}
			i += j + 1
			t.scan = scanEsc
			continue
		}
		if d, ok := t.observe(p[i]); ok {
			if i > flushed {
				t.vtWrite(p[flushed:i])
			}
			t.writeProbeEnd(p[i:i+1], d)
			flushed = i + 1
		}
		i++
	}
	if flushed < len(p) {
		t.vtWrite(p[flushed:])
	}
}

func (t *Terminal) vtWrite(p []byte) {
	call(fnTerminalVTWrite, t.h, uintptr(unsafe.Pointer(&p[0])), uintptr(len(p)))
}

func (t *Terminal) writeProbeEnd(b []byte, d probeDecision) {
	t.activeProbe = &d
	defer func() { t.activeProbe = nil }()
	t.vtWrite(b)
}

func (t *Terminal) observe(b byte) (probeDecision, bool) {
	abort := b == 0x18 || b == 0x1a // CAN, SUB end a sequence
	switch t.scan {
	case scanGround:
		if b == 0x1b {
			t.scan = scanEsc
		}
	case scanEsc:
		t.scan = afterEsc(b)
	case scanEscIntermediate:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b:
			t.scan = scanEsc
		case b >= 0x30 && b <= 0x7e:
			t.scan = scanGround
		}
	case scanCSI:
		switch {
		case abort:
			t.scan = scanGround
		case b == 0x1b:
			t.scan = scanEsc
		case b >= 0x40 && b <= 0x7e:
			t.scan = scanGround
		}
	case scanOSC:
		switch {
		case abort, b == 0x07, b == 0x9c:
			t.scan = scanGround
		case b == 0x1b:
			t.scan = scanEsc
		}
	case scanString:
		switch {
		case abort, b == 0x9c:
			t.scan = scanGround
		case b == 0x1b:
			t.scan = scanEsc
		}
	case scanAPC:
		switch {
		case abort, b == 0x9c:
			t.scan = scanGround
		case b == 'G':
			t.scan, t.scanCtrl, t.scanAbandoned = scanCtrl, t.scanCtrl[:0], false
		case b == 0x1b:
			t.scan = scanEsc
		default:
			t.scan = scanString
		}
	case scanCtrl:
		switch {
		case abort:
			t.scan = scanGround
		case b == ';':
			t.scan = scanPayload
		case b == 0x1b, b == 0x9c:
			if b == 0x1b {
				t.scan = scanEsc
			} else {
				t.scan = scanGround
			}
			if !t.scanAbandoned {
				return t.decideProbe(t.scanCtrl)
			}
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
		case b == 0x1b, b == 0x9c:
			if b == 0x1b {
				t.scan = scanEsc
			} else {
				t.scan = scanGround
			}
			if !t.scanAbandoned {
				return t.decideProbe(t.scanCtrl)
			}
		}
	}
	return probeDecision{}, false
}

// afterEsc is the state the byte after an ESC in ground state starts.
func afterEsc(b byte) int {
	switch {
	case b == '[':
		return scanCSI
	case b == ']':
		return scanOSC
	case b == 'P', b == 'X', b == '^':
		return scanString
	case b == '_':
		return scanAPC
	case b == 0x1b:
		return scanEsc
	case b >= 0x20 && b <= 0x2f:
		return scanEscIntermediate
	default:
		return scanGround
	}
}

// controlValues splits graphics control data into its key=value pairs.
func controlValues(ctrl []byte) map[byte]string {
	values := map[byte]string{}
	for pair := range bytes.SplitSeq(ctrl, []byte(",")) {
		k, v, found := bytes.Cut(pair, []byte("="))
		if len(k) != 1 || !found {
			continue
		}
		values[k[0]] = string(v)
	}
	return values
}

func controlUint(values map[byte]string, key byte) (n uint64, present, parsed bool) {
	v, present := values[key]
	if !present {
		return 0, false, false
	}
	n, err := strconv.ParseUint(v, 10, 64)
	return n, true, err == nil
}

// decideProbe returns the answer a probe's declared image earns, when the
// probe is one this layer answers at all.
func (t *Terminal) decideProbe(ctrl []byte) (probeDecision, bool) {
	values := controlValues(ctrl)
	if values['a'] != "q" {
		return probeDecision{}, false
	}
	if _, has := values['e']; has {
		return probeDecision{}, false // a feature query: not a storeability probe
	}
	// Suppression (q), chunking (m), and image number (I, mutually
	// exclusive with i) stay the library's.
	for _, key := range []byte{'q', 'm', 'I'} {
		if n, present, parsed := controlUint(values, key); present && (!parsed || n != 0) {
			return probeDecision{}, false
		}
	}
	if o, has := values['o']; has && o != "z" {
		return probeDecision{}, false
	}
	id, present, parsed := controlUint(values, 'i')
	if !present || !parsed || id == 0 || id > 0xffffffff {
		return probeDecision{}, false
	}
	// Bytes per pixel of the declared format. A format the library
	// lacks (indexed 8 and 16, or anything else) keeps the library's
	// own refusal rather than a promise it could not keep.
	bpp := uint64(4)
	var format uint64
	if f, present, parsed := controlUint(values, 'f'); present {
		if !parsed {
			return probeDecision{}, false
		}
		format = f
		switch f {
		case 0, 32, 100: // RGBA, RGBA, PNG (decoded to RGBA)
		case 24:
			bpp = 3
		default:
			return probeDecision{}, false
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
		return probeDecision{}, false
	}
	if t.imageLimit == 0 {
		// With storage disabled the library answers no probe at all,
		// which already refuses it.
		return probeDecision{}, false
	}
	d := probeDecision{id: uint32(id), ok: true, reason: probeStoreable}
	switch {
	case !medium:
		d.ok, d.reason = false, probeMedium
	default:
		// Only dimensions declared together bound the pixel size, though
		// either axis past maxImageSide is always unstoreable. With one
		// absent, a PNG's dimensions come from its payload, which a
		// probe's is not validated; a bare probe asks only whether
		// storage exists.
		s, sPresent, sParsed := controlUint(values, 's')
		v, vPresent, vParsed := controlUint(values, 'v')
		if (sPresent && !sParsed) || (vPresent && !vParsed) {
			return probeDecision{}, false
		}
		if (sPresent && s > maxImageSide) || (vPresent && v > maxImageSide) {
			d.ok, d.reason = false, probeTooLarge
		} else if sPresent && vPresent {
			if s == 0 || v == 0 {
				if format != 100 {
					d.ok, d.reason = false, probeTooLarge
				}
			} else if size := s * v * bpp; size > t.imageLimit || size > maxImageBytes {
				d.ok, d.reason = false, probeTooLarge
			}
		}
	}
	return d, true
}

// rewriteProbeReply answers the active probe instead of the library, when
// the library's answer disagrees with what the declared image earns.
// p is a reply the library wrote, valid only for this call; a rewritten
// reply is a fresh slice. Anything but exactly one graphics reply
// matching the active probe passes unchanged.
func (t *Terminal) rewriteProbeReply(p []byte) []byte {
	d := t.activeProbe
	if d == nil || len(p) < 6 ||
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
	values := controlValues(p[3:semi])
	id, present, parsed := controlUint(values, 'i')
	if !present || !parsed || id != uint64(d.id) {
		return p
	}
	t.activeProbe = nil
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
