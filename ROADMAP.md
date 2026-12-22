# Roadmap

Ideas that are not built. None of them has a date.

## Station file

- Flows: a `flow` name on an edge, drawn as one colour per flow.
- Station descriptions (`does`) and a `tech` tag.
- Callers and evidence recorded in the file.
- Several labelled edges between the same two stations, if combined labels turn out too crowded.

## Map page

- Decision prompts ("Your call") for the reviewer to answer.
- Failure simulation.

## Hosting

- Running `diffora serve` for other people: its own credentials, quotas and a queue for the LLM work.
- Self-hosted shared links: colleagues open a review from your Docker setup, sign in with GitHub, and comment as themselves.

## Internals

- Replace the YAML subset parser in `internal/stationfile/yamlsubset` with `gopkg.in/yaml.v3`.

## Telemetry

- Sending the opt-in usage analytics. The `telemetry` config key exists, but nothing is sent.
