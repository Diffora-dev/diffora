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

### Reviewing

**Route**:
The ordered walk through a pull request that the review sidebar offers.
_Avoid_: tour, stories, walkthrough

**Stop**:
One step of a route.
_Avoid_: story, step
