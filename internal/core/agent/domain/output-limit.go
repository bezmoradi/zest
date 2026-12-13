package domain

import "fmt"

const MaxOutputLimitContinues = 2

const OutputLimitContinueText = "Your last reply hit the output token limit and was cut off, so Zest discarded it: none of its tool calls ran. Continue the task in smaller steps, such as several smaller edits or a shorter answer."

type OutputLimitContinue struct {
	Try int
}

func (c OutputLimitContinue) Notice() string {
	return fmt.Sprintf("reply cut off at the output limit and discarded; asking the model to continue in smaller steps (%d of %d)", c.Try, MaxOutputLimitContinues)
}
