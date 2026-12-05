package app

import "time"

func timeNowNano() int64 { return time.Now().UnixNano() }

func now() time.Time { return time.Now().UTC() }
