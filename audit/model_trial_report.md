# Isolated Blind Model Trial Report

## Protocol

This trial ran an independent external AI model (`gemini-4-carbon-low` via Google Gemini API in an isolated read-only clean-room session with zero filesystem/shell tool calls) on a physically isolated clean-room workspace containing only the starter source tree and `instruction.md`. Hidden tests, solutions, checkpoints, and audit files were absent during every model turn and were never shown or applied to the trial workspace.

## Measured Results

| Step | Stage | Model | Input / Output Tokens (API Metered) | Wall Time | Outcome |
| ---: | :--- | :--- | :--- | ---: | :--- |
| 1 | blind_model_attempt_m1 | gemini-4-carbon-low | 22879 / 6521 | 64.021 s | edited 3 file(s) |
| 2 | blind_model_attempt_m2 | gemini-4-carbon-low | 19153 / 4368 | 32.518 s | edited 4 file(s) |
| 3 | blind_model_attempt_m3 | gemini-4-carbon-low | 18374 / 899 | 11.585 s | edited 2 file(s) |
| 4 | blind_model_attempt_m4 | gemini-4-carbon-low | 19544 / 3270 | 31.499 s | edited 2 file(s) |
| 5 | blind_model_live_grading | gemini-4-carbon-low (cumulative clean-room diff) | 0 / 0 | 37.699 s | exit 1 |

## Calibration Summary

- Total API-metered tokens consumed: `79950` input tokens, `15058` output tokens.
- Distinct files modified autonomously by the blind model: `11` (`workspace/bookmarks.go, workspace/errors.go, workspace/etag.go, workspace/handlers.go, workspace/idempotency.go, workspace/images.go, workspace/middleware.go, workspace/pagination.go, workspace/pgstore.go, workspace/render.go, workspace/validation.go`).
- Complete unified diff preserved in `audit/model_trial_diff.patch` (`29456` bytes), verified clean with `git apply --check`.
- Final blind model live grading outcome: `exit 1` (`exit 1`).
