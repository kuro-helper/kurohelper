package kurohelpererrors

import "errors"

var (
	// option not found error
	ErrOptionNotFound = errors.New("option: option not found")
	// option translate fail error
	ErrOptionTranslateFail = errors.New("option: value translate fail")
)

// CustomID(CID) error
var (
	// cid wrong format
	ErrCIDWrongFormat = errors.New("cid: wrong format")
	// cid behavior mismatch
	ErrCIDBehaviorMismatch = errors.New("cid: behavior mismatch")
)

// Utils error
var (
	// wrong time.Time format
	ErrTimeWrongFormat = errors.New("time: wrong format")
	// target user has private game data enabled
	ErrPrivateGameData = errors.New("user: private game data enabled")
)
