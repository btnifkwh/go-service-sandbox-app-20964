# Isolated Blind Model Trial Report

## Protocol

This trial ran an independent external AI model (`gpt-6.3-astra` via OpenAI Codex CLI `--json`) inside a physically isolated clean-room workspace containing only the starter source tree and task environment. Hidden tests, solutions, checkpoints, and audit files were absent during every model turn and were never shown or applied to the trial workspace.

## Measured Results

| Step | Stage | Model | Input / Output Tokens (API Metered) | Wall Time | Outcome |
| ---: | :--- | :--- | :--- | ---: | :--- |
| 1 | blind_model_attempt_m1 | gpt-6.3-astra | 21233 / 1647 | 38.74 s | edited 1 file(s) |
| 2 | blind_model_attempt_m2 | gpt-6.3-astra | 18274 / 2833 | 62.47 s | edited 4 file(s) |
| 3 | blind_model_attempt_m3 | gpt-6.3-astra | 17786 / 857 | 21.497 s | edited 2 file(s) |
| 4 | blind_model_attempt_m4 | gpt-6.3-astra | 18431 / 2950 | 63.323 s | edited 2 file(s) |
| 5 | blind_model_live_grading | gpt-6.3-astra (cumulative clean-room diff) | 0 / 0 | 130.261 s | exit 1; FAIL	sandbox.local/verifier	40.674s / FAIL |

## Calibration Summary

- Total API-metered tokens consumed: `75724` input tokens, `8287` output tokens.
- Distinct files modified autonomously by the blind model: `9` (`workspace/errors.go, workspace/etag.go, workspace/handlers.go, workspace/idempotency.go, workspace/images.go, workspace/middleware.go, workspace/pagination.go, workspace/render.go, workspace/validation.go`).
- Complete unified diff preserved in `audit/model_trial_diff.patch` (`28566` bytes), verified clean with `git apply --check`.
- Final blind model live grading outcome: `exit 1` (`exit 1; FAIL	sandbox.local/verifier	40.674s | FAIL`).
