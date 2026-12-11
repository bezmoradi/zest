package domain

var retryableEnds = map[string]bool{
	EndOutputLimit.String():         true,
	EndRefused.String():             true,
	EndContextLimit.String():        true,
	EndResponseInterrupted.String(): true,
	EndUnexpectedStop.String():      true,
}

func Retryable(reason string) bool {
	return retryableEnds[reason]
}
