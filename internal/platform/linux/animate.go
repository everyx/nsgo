//go:build linux && !android

package linux

import (
	"runtime"
	"slices"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/platform/scrollbar"
)

const (
	// stallMillis is how often a running clock checks that the frame clock ticks, and how long it goes without a tick before the check ticks in its place.
	stallMillis = 100

	allProperties = driver.TransitionDrawn
)

// transition is a view's style animating from one ViewStyle to the next.
type transition struct {
	from, to   driver.ViewStyle
	created    time.Time
	start      time.Time // after the delay
	firstFrame bool
	duration   time.Duration
	curve      driver.Curve
	props      driver.TransitionProperty
	shown      driver.ViewStyle
}

// styleOf returns the style v shows now: mid transition, or its own,
// with the values the animator binds over it.
func (w *window) styleOf(v *view) *driver.ViewStyle { return v.shownStyle() }

func (v *view) shownStyle() *driver.ViewStyle {
	s := v.viewStyle()
	if v.transition != nil {
		s = &v.transition.shown
	}
	if v.animated != nil {
		return new(v.animated.Apply(*s))
	}
	return s
}

// shownOpacity is shownStyle's opacity.
func (v *view) shownOpacity() float32 {
	switch {
	case v.animated != nil && v.animated.Has(driver.PropOpacity):
		return v.animated.Opacity
	case v.transition != nil:
		return v.transition.shown.Opacity
	}
	return v.viewStyle().Opacity
}

// opacityChanged has syncPickCovers look again once v, whose shown opacity was was, starts or stops being fully transparent: GTK's picking passes through it only then, so the frames of a fade in between leave the covers alone.
func (w *window) opacityChanged(v *view, was float32) {
	if len(w.nativeTargets) > 0 && (was <= 0) != (v.shownOpacity() <= 0) {
		w.pickCoversStale = true
	}
}

// setStyle applies v's new style, animating to it when it has a
// transition.
func (w *window) setStyle(v *view, s *driver.ViewStyle) {
	// The first style shows at once, unless the view was created by an
	// earlier batch: then it changes from the default style.
	styled := v.styled || v.born != w.batch
	t := s.Transition
	canTransition := styled && t.Duration > 0 && !w.motionReduced()
	var from driver.ViewStyle
	if canTransition {
		from = *w.styleOf(v)
	}
	restart := false
	if !s.Animation.Equal(v.viewStyle().Animation) || !styled {
		v.keyframeStart, restart = time.Now(), true
	}
	cursorChanged := v.viewStyle().Cursor != s.Cursor || v.viewStyle().CursorImage != s.CursorImage
	v.style, v.styled, v.transition = s, true, nil
	if restart {
		w.startKeyframes(v)
	}
	if cursorChanged {
		w.setCursor(v)
	}
	if !canTransition {
		return
	}
	props := t.Properties
	if props == 0 {
		props = allProperties
	}
	first, last := driver.MixStyles(from, *s, 0, props), driver.MixStyles(from, *s, 1, props)
	if first == last {
		return
	}
	now := time.Now()
	v.transition = &transition{from: from, to: *s, created: now, start: now.Add(t.Delay), firstFrame: true, duration: t.Duration,
		curve: t.Easing, props: props, shown: first}
	w.animate(v)
}

// startKeyframes ticks v's keyframes, or parks endless ones while v is out of view.
func (w *window) startKeyframes(v *view) {
	a := v.viewStyle().Animation
	switch {
	case !a.Active() || w.motionReduced():
		delete(w.hiddenKeyframes, v)
	case a.Iterations <= 0 && !w.viewVisible(v.id):
		w.parkHiddenKeyframe(v)
	default:
		delete(w.hiddenKeyframes, v)
		w.animate(v)
	}
}

// reviseKeyframes stops or resumes the views' keyframes after reduced motion changed.
func (w *window) reviseKeyframes() {
	for _, v := range w.views {
		if v != nil && !v.deleted && v.viewStyle().Animation.Active() {
			w.startKeyframes(v)
			w.moved(v)
			w.changed(v)
		}
	}
}

// scrollAnimated scrolls v to offset over a moment, or at once when the
// user turned animation effects off.
func (w *window) scrollAnimated(v *view, offset driver.Point) {
	if w.motionReduced() {
		if w.scrollTo(v, offset) {
			w.restScroll(v)
		}
		return
	}
	// Within the content, as an offset past it, such as an end the app does not know, would end the way there in a frame or two.
	v.scrolling = &scrollbar.OffsetAnimation{From: v.offset, To: v.clampOffset(offset, false), Start: time.Now()}
	w.animate(v)
}

// animate ticks v's animations each frame until they end.
func (w *window) animate(v *view) {
	if slices.Contains(w.animating, v) {
		return
	}
	w.animating = append(w.animating, v)
	w.startClock()
}

// startClock ticks every frame until nothing animates: no transition or scroll, no animator run, no layout animation, no animated image and no frame the app waits for. It ticks from the surface's GdkFrameClock, at the display's rate, and while that clock stands still, as it does for a window not shown, a timer checking it every stallMillis ticks in its place, so animations still end and the app's frames still come.
func (w *window) startClock() {
	if !w.ticking && !w.closing.Load() {
		w.tickID = gtkWidgetAddTickCallback(w.surface, cbTick, w.handle, 0)
		w.watchID = gTimeoutAdd(stallMillis, cbTickWatch, w.handle)
		w.ticked = time.Now()
		w.ticking = true
		w.clockOn.Store(true)
		startYielding()
	}
}

// stopClock removes the frame clock's callback and the timer watching it but the one running now, which ends by returning 0.
func (w *window) stopClock(fromFrameClock bool) {
	if fromFrameClock {
		gSourceRemove(w.watchID)
	} else {
		gtkWidgetRemoveTickCallback(w.surface, w.tickID)
	}
	w.tickID, w.watchID = 0, 0
	w.ticking = false
	stopYielding()
}

// reportScroll reports a scroll view's offset. While the app waits for a
// display frame, the report rides with it: the engine handles both in one
// pass, where a report that woke it on its own cost a second pass and
// commit every frame of an app scrolling in its frames.
func (w *window) reportScroll(ev driver.Event) {
	if w.engine == nil {
		return
	}
	scrollbar.Report(w.engine, ev, w.frameWanted.Load())
}

// animatorReport hands what the animator reports to the engine.
func (w *window) animatorReport(ev driver.Event) { w.engine.Dispatch(ev) }

func (w *window) viewVisible(id driver.NodeID) bool {
	v := w.view(id)
	if v == nil || v.deleted {
		return false
	}
	for steps := 0; v != nil && steps < 4096; steps++ {
		if v.viewStyle().Hidden {
			return false
		}
		if v.id == w.root {
			return true
		}
		v = v.parent
	}
	return false
}

func (w *window) animatorWantsFrames() bool {
	return w.animator.WantsFrames(w.viewVisible)
}

func (w *window) parkHiddenKeyframe(v *view) {
	if w.hiddenKeyframes == nil {
		w.hiddenKeyframes = map[*view]bool{}
	}
	w.hiddenKeyframes[v] = true
}

func (w *window) wakeHiddenKeyframes() {
	for v := range w.hiddenKeyframes {
		if v.deleted || !v.viewStyle().Animation.Active() || v.viewStyle().Animation.Iterations > 0 || w.motionReduced() {
			delete(w.hiddenKeyframes, v)
			continue
		}
		if w.viewVisible(v.id) {
			delete(w.hiddenKeyframes, v)
			w.animate(v)
		}
	}
}

func (w *window) stopDeadline() {
	if w.deadlineID != 0 {
		gSourceRemove(w.deadlineID)
		w.deadlineID = 0
		w.deadlineAt = 0
	}
}

func (w *window) syncDeadline() {
	if w.closing.Load() || w.ticking || !w.animator.Running() || w.animatorWantsFrames() {
		w.stopDeadline()
		return
	}
	now := w.monotonic(time.Now())
	at, ok := w.animator.Deadline(now)
	if !ok {
		w.stopDeadline()
		return
	}
	if w.deadlineID != 0 && at >= w.deadlineAt && at-w.deadlineAt < 2*time.Millisecond {
		return
	}
	w.stopDeadline()
	ms := uint32(max(int64((at-now)/time.Millisecond), 1))
	w.deadlineID = gTimeoutAdd(ms, cbDeadline, w.handle)
	w.deadlineAt = at
}

func deadlineCallback(data uintptr) int32 {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return 0
	}
	w.deadlineID = 0
	w.deadlineAt = 0
	if w.animator.Running() {
		w.animator.Step(w.monotonic(time.Now()))
		w.showAnimated()
	}
	if w.animatorWantsFrames() {
		w.startClock()
	}
	w.syncDeadline()
	return 0
}

// animations applies a batch's changes to the animation graph.
func (w *window) animations(ops []driver.AnimationOp) {
	w.animator.Apply(ops)
	if w.animatorWantsFrames() {
		w.startClock()
	}
	w.syncDeadline()
}

// showAnimated draws the views whose bound values changed with them.
func (w *window) showAnimated() {
	w.animator.Changed(func(id driver.NodeID, vals driver.AnimatedValues) {
		v := w.view(id)
		if v == nil {
			return
		}
		var prev driver.AnimatedValues
		if v.animated != nil {
			prev = *v.animated
		}
		was := v.shownOpacity()
		if vals.Set == 0 {
			v.animated = nil
		} else {
			copy := vals
			v.animated = &copy
		}
		w.opacityChanged(v, was)
		w.invalidate(v, classifyAnimatedInvalidation(prev, vals, v.viewStyle().BackfaceHidden))
	})
	if w.pickCoversStale {
		w.syncPickCovers()
	}
	if ch := canvases.Load(); ch != nil {
		ch.changedCanvases(w)
	}
	if nh := natives.Load(); nh != nil {
		nh.changedNatives(w)
	}
	if sh := shaders.Load(); sh != nil {
		sh.changedShaders(w)
	}
	w.repinBound()
	if w.animatorWantsFrames() {
		if sh := shaders.Load(); sh != nil {
			sh.staleEffects(w)
		}
	}
}

// monotonic is the animator's clock: time since the window opened.
func (w *window) monotonic(now time.Time) time.Duration { return now.Sub(w.epoch) }

// tickCallback is a frame of the surface's GdkFrameClock, in its update phase: it moves every animation to now and runs the frame the app waits for at the clock's frame time.
func tickCallback(widget, clock, data uintptr) int32 {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return 0
	}
	w.ticked = time.Now()
	loopWork.checkLate(w.ticked)
	done := w.measuring(true)
	w.tick(frameTime(clock), true)
	done()
	runtime.Gosched()
	// The callback stays while something animates.
	return boolInt(w.ticking)
}

// tickWatchCallback ticks in the frame clock's place while it has not ticked for stallMillis.
func tickWatchCallback(data uintptr) int32 {
	w := windowOf(data)
	if w == nil || w.closing.Load() {
		return 0
	}
	if time.Since(w.ticked) >= stallMillis*time.Millisecond {
		done := w.measuring(true)
		w.tick(time.Time{}, false)
		done()
		runtime.Gosched()
	}
	return boolInt(w.ticking)
}

// frameTime is the frame time of a GdkFrameClock, when its frame began on g_get_monotonic_time's clock in microseconds, on time.Now's base.
func frameTime(clock uintptr) time.Time {
	return driver.DisplayTime(time.Duration(gdkFrameClockGetFrameTime(clock))*time.Microsecond, time.Duration(gGetMonotonicTime())*time.Microsecond)
}

// keyframeDrawAction is what GTK must do for a view's running keyframe.
type keyframeDrawAction uint8

const (
	// keyframeRedraw draws v's widget alone: its keyframe stays in its snapshot.
	keyframeRedraw keyframeDrawAction = iota
	// keyframeReallocate allocates v's parent, as its placement takes or
	// leaves the keyframe.
	keyframeReallocate
)

// keyframeDraw records whether v draws its keyframe in its snapshot
// (drawKeyframe) and reports what GTK must do for the frame: allocate v's
// parent once when the answer flipped, as NSH's moved() does when
// uses_draw_extra changes (nsh-platform-linux view.rs), or allocate it while
// the keyframe stays in the placement, and redraw v alone while it stays in
// the snapshot.
func (w *window) keyframeDraw(v *view) keyframeDrawAction {
	drawn := v.drawKeyframe()
	flipped := v.setKeyframeDrawn(drawn)
	if !drawn || flipped {
		return keyframeReallocate
	}
	return keyframeRedraw
}

// keyframeChanged records whether v draws its keyframe in its snapshot
// (drawKeyframe) after one of its inputs changed, reporting whether that
// flipped: a flip moves the keyframe into or out of v's placement, so its
// parent is allocated once, as NSH's moved() does when uses_draw_extra
// changes.
func (w *window) keyframeChanged(v *view) bool {
	if v == nil || !v.setKeyframeDrawn(v.drawKeyframe()) {
		return false
	}
	w.movedPlaced(v)
	return true
}

// setKeyframeDrawn records whether v draws its keyframe in its snapshot,
// reporting whether that changed.
func (v *view) setKeyframeDrawn(drawn bool) bool {
	if v.keyframeDrawn == drawn {
		return false
	}
	v.keyframeDrawn = drawn
	return true
}

// step moves v's animations to now and reports whether one goes on.
func (w *window) step(v *view, now time.Time, displayFrame bool) bool {
	keep := false
	if v.barTicking {
		if w.barDrag != nil && w.barDrag.v == v {
			v.barShown = now
		} else if a := scrollbar.IndicatorAlpha(now.Sub(v.barShown)); a != v.barAlpha {
			v.barAlpha = a
			w.changed(v)
		}
		if v.barAlpha <= 0 {
			v.barTicking = false
			if w.barDrag == nil && w.pointerIn {
				w.updatePointerCursor()
			}
		} else {
			keep = true
		}
	}
	if t := v.transition; t != nil {
		if t.firstFrame && now.After(t.created) {
			t.firstFrame = false
			if displayFrame {
				if shift, ok := driver.FirstFrameStall(0, now.Sub(t.created), 0); ok {
					t.start = t.start.Add(shift)
				}
			}
		}
		if now.Before(t.start) {
			return true
		}
		elapsed := now.Sub(t.start)
		prev := t.shown
		if elapsed >= t.duration {
			v.transition = nil
			if v.kind == driver.KindScroll && (prev.ChildPerspective > 0 || t.from.ChildPerspective > 0 || t.to.ChildPerspective > 0) {
				w.syncScrollContent(v)
			}
			inv, allocSelf := classifyStyleInvalidation(&prev, &t.to, false, false)
			w.invalidate(v, inv)
			// The transition no longer keeps the keyframe out of the snapshot,
			// which invalidate may not have noticed (invalidateNone).
			w.keyframeChanged(v)
			if allocSelf {
				if v.widget != 0 {
					w.queueAllocate(v.widget)
				}
				w.redrawCanvasesUnder(v)
			}
		} else {
			p := t.curve.At(float64(elapsed) / float64(t.duration))
			t.shown = driver.MixStyles(t.from, t.to, p, t.props)
			inv, allocSelf := classifyStyleInvalidation(&prev, &t.shown, false, false)
			w.invalidate(v, inv)
			if allocSelf {
				if v.widget != 0 {
					w.queueAllocate(v.widget)
				}
				w.redrawCanvasesUnder(v)
			}
			keep = true
		}
	}
	if a := v.viewStyle().Animation; a.Active() && !w.motionReduced() {
		if a.Iterations <= 0 && !keep && !w.viewVisible(v.id) {
			w.parkHiddenKeyframe(v)
		} else {
			switch w.keyframeDraw(v) {
			case keyframeReallocate:
				w.moved(v)
			default:
				w.changed(v)
			}
			if a.Keyframes.MovesBounds() {
				w.redrawCanvasesUnder(v)
			}
			if _, running := a.At(now.Sub(v.keyframeStart)); running {
				keep = true
			}
		}
	} else if v.setKeyframeDrawn(false) {
		// The animation stopped or its style left it: v's placement takes the
		// keyframe again, with one allocation of its parent.
		w.moved(v)
		w.redrawCanvasesUnder(v)
	}
	if w.wheelGesture && w.wheeled == v {
		// Fingers resting on the touchpad hold the view, which settles once they lift (wheelEnd).
	} else if velocity, ok := v.wheel.Settled(now); ok {
		w.settle(v, velocity)
	} else if v.wheel.Turning() && v.scrolling == nil {
		keep = true
	}
	if w.stepGlide(v, now) {
		keep = true
		if v.refreshing {
			gtkWidgetQueueDraw(v.widget)
		}
	}
	if s := v.scrolling; s != nil {
		at, done := s.At(now)
		w.scrollTo(v, at)
		if done {
			v.scrolling = nil
			if s.Momentum {
				w.scrollEvent(v, driver.EventMomentumEnd)
			}
			w.restScroll(v)
		} else {
			keep = true
		}
	}
	if zm := v.zooming; zm != nil {
		x := min(float64(now.Sub(zm.start))/float64(scrollbar.Animation), 1)
		at, z := zm.ease.Step(v.scrollConfig(), v.frame.Size, v.size, scrollbar.EaseOut(x))
		v.zoom = z
		w.moveOffset(v, at)
		if x >= 1 {
			v.zooming = nil
			w.restScroll(v)
		} else {
			keep = true
		}
	}
	return keep
}

// stepCaption advances the caption buttons' fades to now, reports whether
// one goes on, and redraws the buttons once while any was running at entry
// (including the tick it settles in, so its last frame shows the target).
func (w *window) stepCaption(now time.Time) bool {
	anyActive := false
	for _, f := range w.caption.fades {
		anyActive = anyActive || f.active
	}
	if !anyActive {
		return false
	}
	if w.motionReduced() {
		for i := range w.caption.fades {
			w.caption.fades[i].active = false
		}
		w.redrawCaption()
		return false
	}
	running := false
	for i := range w.caption.fades {
		f := &w.caption.fades[i]
		if !f.active {
			continue
		}
		if now.Sub(f.start) >= captionTransitionDuration {
			f.active = false
		} else {
			running = true
		}
	}
	w.redrawCaption()
	return running
}

// tick moves every animation to now and repaints, and runs the frame the app waits for at at, the zero time for the engine's clock; fromFrameClock says the frame clock's callback runs it, rather than the timer standing in for it.
func (w *window) tick(at time.Time, fromFrameClock bool) {
	defer w.reportGeometry()
	now := time.Now()
	live := w.animating[:0]
	for _, v := range w.animating {
		if v.deleted {
			continue
		}
		was := v.shownOpacity()
		if w.step(v, now, fromFrameClock) {
			live = append(live, v)
		}
		w.opacityChanged(v, was)
	}
	clear(w.animating[len(live):])
	w.animating = live
	running := false
	if w.animator.Running() {
		if fromFrameClock {
			w.animator.StepFrame(w.monotonic(now))
		} else {
			w.animator.Step(w.monotonic(now))
		}
		running = w.animatorWantsFrames()
	}
	w.showAnimated()
	if w.stepLayout(now, fromFrameClock) {
		running = true
	}
	if w.stepImages(now) {
		running = true
	}
	if w.stepCaption(now) {
		running = true
	}
	if w.stepSelectionAutoScroll(now) {
		running = true
	}
	if w.frameWanted.Swap(false) && w.engine != nil {
		w.engine.FrameAt(at)
	}
	// A frame the engine asks for as the clock stops either finds it
	// stopped and starts it, or keeps it going here.
	if len(live) == 0 && !running {
		w.clockOn.Store(false)
		if w.frameWanted.Load() {
			w.clockOn.Store(true)
		} else {
			w.stopClock(fromFrameClock)
			w.syncDeadline()
		}
	}
}
