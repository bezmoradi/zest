package domain

func ExitCodeFor(end RunEnd) int {
	switch end.Reason {
	case EndCancelled:
		return ExitInterrupted
	case EndRefused, EndContextLimit, EndCompactionFailed:
		return ExitCannotGoOn
	case EndLimit:
		return ExitLimit
	case EndFinished:
		if end.SeriousFindings > 0 {
			return ExitSerious
		}
		if end.NoChannelDenials > 0 {
			return ExitNoApproval
		}
		return ExitSuccess
	default:
		return ExitError
	}
}
