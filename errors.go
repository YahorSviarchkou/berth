package main

import (
	"encoding/json"
	"errors"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
	"github.com/YahorSviarchkou/berth/internal/update"
)

// errorCodes are the errors the frontend acts on, sent as the cause's
// code beside the message so it never parses the message text.
var errorCodes = []struct {
	err  error
	code string
}{
	{apps.ErrEnvFileMissing, "env-file-missing"},
	{scenarios.ErrNotBuilt, "not-built"},
	{update.ErrNotSaved, "update-not-saved"},
	{update.ErrUnreachable, "update-unreachable"},
	{update.ErrBadAnswer, "update-bad-answer"},
}

// marshalError gives an error the frontend acts on a code: it reaches the
// frontend as the rejected call's cause, {"code": …}. Other errors keep
// Wails' default.
func marshalError(err error) []byte {
	for _, c := range errorCodes {
		if errors.Is(err, c.err) {
			data, jsonErr := json.Marshal(struct {
				Code string `json:"code"`
			}{c.code})
			if jsonErr != nil {
				return nil
			}
			return data
		}
	}
	return nil
}
