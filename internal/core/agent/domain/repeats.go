package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
)

const (
	RepeatWindow  = 10
	RepeatStopsAt = 6
)

type fingerprint [sha256.Size]byte

type pastCall struct {
	call   fingerprint
	result fingerprint
}

type RepeatWatch struct {
	past []pastCall
}

func (w *RepeatWatch) Stops(name string, input []byte) bool {
	call := callPrint(name, input)
	same := map[fingerprint]int{}
	for _, p := range w.past {
		if p.call != call {
			continue
		}
		same[p.result]++
		if same[p.result] == RepeatStopsAt-1 {
			return true
		}
	}
	return false
}

func (w *RepeatWatch) Record(name string, input []byte, out Outcome) {
	if len(w.past) == RepeatWindow-1 {
		w.past = slices.Delete(w.past, 0, 1)
	}
	w.past = append(w.past, pastCall{call: callPrint(name, input), result: resultPrint(out)})
}

func DescribeRepeat(tool string) string {
	return fmt.Sprintf("the run stopped because the model asked for the same %q call with the same input %d times within %d tool calls, and the first %d all got the same result; the last one didn't run",
		tool, RepeatStopsAt, RepeatWindow, RepeatStopsAt-1)
}

func callPrint(name string, input []byte) fingerprint {
	h := sha256.New()
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(len(name))))
	h.Write([]byte(name))
	h.Write(input)
	return fingerprint(h.Sum(nil))
}

func resultPrint(out Outcome) fingerprint {
	h := sha256.New()
	if out.IsError {
		h.Write([]byte{1})
	} else {
		h.Write([]byte{0})
	}
	content := out.Content
	if out.WithoutID != "" {
		content = out.WithoutID
	}
	h.Write([]byte(content))
	return fingerprint(h.Sum(nil))
}
