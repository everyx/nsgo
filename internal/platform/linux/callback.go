//go:build linux && !android

package linux

// purego keeps every NewCallback trampoline for the process's life, so
// the backend makes one per callback shared by every window, view and
// menu item, rather than one per connection. Menu items and entries are
// rebuilt as an app changes sections, and per-connection trampolines
// would exhaust purego's limit.
var (
	cbCloseRequest   uintptr
	cbApply          uintptr
	cbSyncPopups     uintptr
	cbPresentPainted uintptr
	cbRun            uintptr
	cbPangoWork      uintptr
	cbWindowState    uintptr
	cbMapped         uintptr
	cbLevelMapped    uintptr
	cbWindowMapped   uintptr
	cbActivity       uintptr

	cbPreviewSelection  uintptr
	cbPreviewProperties uintptr
	cbPreviewOwner      uintptr
	cbWaylandExported   uintptr
	cbWaylandHostPoll   uintptr

	cbClickPressed     uintptr
	cbClickReleased    uintptr
	cbMotion           uintptr
	cbLeave            uintptr
	cbDragBegin        uintptr
	cbDragUpdate       uintptr
	cbDragEnd          uintptr
	cbZoomChanged      uintptr
	cbRotateChanged    uintptr
	cbGestureEnd       uintptr
	cbScroll           uintptr
	cbScrollBegin      uintptr
	cbScrollEnd        uintptr
	cbScrollDecelerate uintptr
	cbKeyPressed       uintptr
	cbKeyReleased      uintptr
	cbPinchTimeout     uintptr

	cbCaretBlink      uintptr
	cbEntryChanged    uintptr
	cbEntryActivate   uintptr
	cbEntryFocusEnter uintptr
	cbEntryFocusLeave uintptr
	cbControlFocus    uintptr
	cbAlertChosen     uintptr

	cbWebLoadChanged         uintptr
	cbWebLoadFailed          uintptr
	cbWebProcessTerminated   uintptr
	cbWebNavigationChanged   uintptr
	cbWebHistoryChanged      uintptr
	cbWebResourceStarted     uintptr
	cbWebPolicy              uintptr
	cbWebCreate              uintptr
	cbWebPermission          uintptr
	cbWebMessage             uintptr
	cbWebMap                 uintptr
	cbWebFocusIn             uintptr
	cbWebFocusOut            uintptr
	cbWebKey                 uintptr
	cbWebButton              uintptr
	cbWebMotion              uintptr
	cbWebScroll              uintptr
	cbWebScrollBegin         uintptr
	cbWebScrollEnd           uintptr
	cbWebScrollDecelerate    uintptr
	cbWebDownloadStarted     uintptr
	cbWebDownloadDestination uintptr
	cbWebDownloadReceived    uintptr
	cbWebDownloadFinished    uintptr
	cbWebDownloadFailed      uintptr
	cbWebScheme              uintptr

	cbShield               uintptr
	cbTouch                uintptr
	cbViewClassInit        uintptr
	cbViewPassClassInit    uintptr
	cbViewPassContains     uintptr
	cbViewDispose          uintptr
	cbViewSizeAllocate     uintptr
	cbViewFocus            uintptr
	cbViewSnapshot         uintptr
	cbRangeIfaceInit       uintptr
	cbRangeSetCurrentValue uintptr
	cbVideoPrepared        uintptr
	cbVideoPlaying         uintptr
	cbVideoSize            uintptr
	cbVideoContents        uintptr
	cbVideoEnded           uintptr
	cbVideoError           uintptr
	cbVideoProgress        uintptr
	cbVideoLoadTimeout     uintptr

	cbSettingsChanged       uintptr
	cbAccentChanged         uintptr
	cbPortalAccentChanged   uintptr
	cbDisplaysChanged       uintptr
	cbCurrentDisplayChanged uintptr
	cbMenuActivate          uintptr
	cbMenuIconVisible       uintptr
	cbTick                  uintptr
	cbTickWatch             uintptr
	cbYield                 uintptr
	cbRevealLayout          uintptr

	cbNotificationAction    uintptr
	cbNotificationClosed    uintptr
	cbNotificationReplied   uintptr
	cbGlobalHotKeyResponse  uintptr
	cbGlobalHotKeyActivated uintptr
	cbColorPickResponse     uintptr
	cbFileChoiceResponse    uintptr
	cbX11HotKeyEvent        uintptr
	cbFrontmostEvent        uintptr
	cbSecretPrompt          uintptr

	cbShaderRender    uintptr
	cbShaderUnrealize uintptr

	cbGPURealize   uintptr
	cbGPUResize    uintptr
	cbGPURender    uintptr
	cbGPUUnrealize uintptr
	cbGPUFlush     uintptr

	cbDropMotion uintptr
	cbDropLeave  uintptr
	cbDrop       uintptr
)

func init() {
	cbCloseRequest = newCallback(closeRequestCallback)
	cbMenuIconVisible = newCallback(menuIconVisibleCallback)
	cbApply = newCallback(applyCallback)
	cbSyncPopups = newCallback(syncPopupsCallback)
	cbPresentPainted = newCallback(presentPaintedCallback)
	cbRun = newCallback(runCallback)
	cbPangoWork = newCallback(pangoWorkCallback)
	cbWindowState = newCallback(windowStateCallback)
	cbMapped = newCallback(mappedCallback)
	cbLevelMapped = newCallback(levelMappedCallback)
	cbWindowMapped = newCallback(windowMappedCallback)
	cbActivity = newCallback(activityCallback)

	cbClickPressed = newCallback(clickPressedCallback)
	cbClickReleased = newCallback(clickReleasedCallback)
	cbMotion = newCallback(motionCallback)
	cbLeave = newCallback(leaveCallback)
	cbDragBegin = newCallback(dragBeginCallback)
	cbDragUpdate = newCallback(dragUpdateCallback)
	cbDragEnd = newCallback(dragEndCallback)
	cbZoomChanged = newCallback(zoomChangedCallback)
	cbRotateChanged = newCallback(rotateChangedCallback)
	cbGestureEnd = newCallback(gestureEndCallback)
	cbScroll = newCallback(scrollCallback)
	cbScrollBegin = newCallback(scrollBeginCallback)
	cbScrollEnd = newCallback(scrollEndCallback)
	cbScrollDecelerate = newCallback(scrollDecelerateCallback)
	cbKeyPressed = newCallback(keyPressedCallback)
	cbKeyReleased = newCallback(keyReleasedCallback)
	cbPinchTimeout = newCallback(pinchTimeoutCallback)

	cbCaretBlink = newCallback(caretBlinkCallback)
	cbEntryChanged = newCallback(entryChangedCallback)
	cbEntryActivate = newCallback(entryActivateCallback)
	cbEntryFocusEnter = newCallback(entryFocusEnterCallback)
	cbEntryFocusLeave = newCallback(entryFocusLeaveCallback)
	cbControlFocus = newCallback(controlFocusCallback)
	cbAlertChosen = newCallback(alertChosenCallback)

	cbShield = newCallback(shieldCallback)
	cbTouch = newCallback(touchCallback)
	cbViewClassInit = newCallback(viewClassInitCallback)
	cbViewPassClassInit = newCallback(viewPassClassInitCallback)
	cbViewPassContains = newCallback(viewPassContainsCallback)
	cbViewDispose = newCallback(viewDisposeCallback)
	cbViewSizeAllocate = newCallback(viewSizeAllocateCallback)
	cbViewFocus = newCallback(viewFocusCallback)
	cbViewSnapshot = newCallback(viewSnapshotCallback)
	cbRangeIfaceInit = newCallback(rangeIfaceInitCallback)
	cbRangeSetCurrentValue = newCallback(rangeSetCurrentValueCallback)

	cbSettingsChanged = newCallback(settingsChangedCallback)
	cbAccentChanged = newCallback(accentChangedCallback)
	cbPortalAccentChanged = newCallback(portalAccentChangedCallback)
	cbDisplaysChanged = newCallback(displaysChangedCallback)
	cbCurrentDisplayChanged = newCallback(currentDisplayChangedCallback)
	cbMenuActivate = newCallback(menuActivateCallback)
	cbTick = newCallback(tickCallback)
	cbTickWatch = newCallback(tickWatchCallback)
	cbYield = newCallback(yieldCallback)
	cbRevealLayout = newCallback(revealLayoutCallback)
	cbWaylandExported = newCallback(waylandExportedCallback)
	cbWaylandHostPoll = newCallback(waylandHostPollCallback)
	cbGlobalHotKeyResponse = newCallback(globalHotKeyResponse)
	cbGlobalHotKeyActivated = newCallback(globalHotKeyActivated)
	cbX11HotKeyEvent = newCallback(x11HotKeyEvent)
	cbFrontmostEvent = newCallback(frontmostEvent)
	cbSecretPrompt = newCallback(secretPromptCompleted)

	cbDropMotion = newCallback(dropMotionCallback)
	cbDropLeave = newCallback(dropLeaveCallback)
	cbDrop = newCallback(dropCallback)
}
