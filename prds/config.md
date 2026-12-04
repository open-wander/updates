# Norman Config

## Session Limits
max_tasks_per_session: 15
warn_at_tasks: 12

## Project
name: updates
repo: https://github.com/open-wander/updates
created: 2026-12-04

## Commands
build: go build ./...
test: go test ./...
lint: go vet ./... && gosec ./...

## Subagent Defaults
default_subagent: golang-pro

## Model Strategy
advisor_mode: auto
advisor_model: opus
default_model: sonnet
quick_model: haiku
progress_compress_after: 10
verify_rigor: single
security_max_reqs_per_prd: 8

## Cleanup
sweep_mode: offer
