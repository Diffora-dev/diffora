# Diffora

Diffora shows a pull request as a metro-style map of the system it changes, so a reviewer sees where a change lives before reading its lines.

## Language

### The system

**Station file**:
The committed description of a repository's system: its stations, edges and hidden files. Lives at `.diffora/stations.yaml`.
_Avoid_: config, map file

**Station**:
One part of the system, drawn as a node on the map.
_Avoid_: component, module, service, node

**Outside station**:
A station that owns no files, standing for something beyond the repository such as an external service or a database.
_Avoid_: external node, dependency

**Group**:
A named set of stations drawn together on the map.
_Avoid_: zone, cluster, area

**Edge**:
A directed connection between two stations, saying one hands work to the other.
_Avoid_: line, road, link, connection

### Ownership

**Own**:
A station owns a file when the file is in the station's file list. The list can name files one by one, or use a pattern like `payments/**` to mean "everything in the payments folder". No file in the repository has two owners.
_Avoid_: claim, contain, belong to

**Unowned**:
Said of a file that no station owns and that is not hidden.
_Avoid_: orphan, unassigned, unclaimed

**Unowned area**:
The region of the map that holds the unowned files of a pull request. It is not a group, and no station is ever drawn in it.
_Avoid_: Unowned zone, Unowned group

**Give an owner**:
To change the station file so that an unowned file is owned by a chosen station.
_Avoid_: claim, assign

**Hide**:
To leave files out of the map entirely because they are not part of the system.
_Avoid_: ignore, exclude

### Scanning

**Scan**:
One run that a user starts to draw the map for a pull request.
_Avoid_: job, analysis

**Stage**:
One part of a scan, such as downloading the code or writing the review route. The user watches a scan move through its stages.
_Avoid_: phase, step, status

**Map result**:
The map drawn for one base commit, one head commit and one station file. The same three always give the same map result, so many scans can share one.
_Avoid_: report, output, snapshot

### Reviewing

**Rule**:
Something the station file says must hold for a station, such as which stations may call it. A pull request is judged by the rules on its base branch.
_Avoid_: policy, check, constraint

**Finding**:
One thing a review says about a pull request: a broken rule, a question for a person, or a comment.
_Avoid_: issue, violation, error

**Outcome**:
What a review decides about a pull request: pass, block or ask.
_Avoid_: verdict, status, result

**Draft**:
The map, route, decisions and recommendation of a pull request while its author can still change them. Diffora writes the first draft; a new commit replaces it with a fresh one.
_Avoid_: first pass, LLM version

**PR page**:
The one page for a pull request. It shows that pull request's latest scan while it runs, then its draft.
_Avoid_: scan page, job page

**Route**:
The ordered walk through a pull request that the review sidebar offers.
_Avoid_: tour, stories, walkthrough

**Stop**:
One step of a route.
_Avoid_: story, step

**Merge**:
To land a pull request in its base branch from Diffora. GitHub decides who may merge and when; Diffora adds no rules of its own.
_Avoid_: land, ship, close

**Conflict**:
A file that the pull request and its base branch both changed in ways git cannot merge on its own.
_Avoid_: clash, merge issue

### Access

**Visitor**:
Anyone on a PR page, signed in or not. A visitor can read the map but cannot change the draft; starting a scan needs sign-in.
_Avoid_: guest, anonymous user, viewer

**Editor**:
A signed-in author, maintainer or admin of the pull request's repository. Only an editor can change the draft.
_Avoid_: owner, admin, collaborator
