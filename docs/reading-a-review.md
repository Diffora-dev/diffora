# Reading a review

A Diffora page for a pull request has three parts that work together: a written review, a route through the changes, and a map of the system. You can use any of them alone. This page explains each.

## The review panel

The side panel holds the written review of the PR:

- a **summary** of what the PR does
- **key changes**
- **risks**
- **decisions** the PR makes
- a **recommendation**

Read this first. It tells you what you are about to review and what deserves care, before you open any code. An LLM writes the review. Pass `-no-route` to `view`, `map` or `serve` to skip it.

If the review is wrong or incomplete, correct it. See [Editing the review and the diagram](/docs/viewing-a-pr#editing-the-review-and-the-diagram).

## The route

The route is a suggested order to read the changes in, one stop per part of the system or group of parts, instead of files in alphabetical order. Each stop says what to look at and why. Work through it from the first stop, and open the code from any stop.

To skip the LLM-written route, add the `-no-route` flag to `diffora view`, `diffora map` or `diffora serve`. Diffora then uses one stop per station.

## The code view

Click any file to open its code, with the changed lines marked. Through `diffora serve` the code view opens any file in the PR's head commit, not only the changed ones. A saved page only has the files it embeds, which are the changed files and the ones around them.

For a file, the panel also lists **callers** (files that call it) and **callees** (files it calls), so you can see what a change could affect without searching. Call tracing works for TypeScript, JavaScript (ES modules), Python, Java and Go. It follows calls through imports, and cannot follow a call on a variable or field (`repo.save(x)`), because that needs a type checker. A missing caller does not prove there is none.

## The map

The map draws the repository as a transit map, and marks where the PR's changes sit in it.

- **Stations** are the parts of the system. A station that owns changed files is highlighted.
- **Lines** join stations. They turn at right angles with rounded corners, lines sharing a gutter run at least 12px apart, and a line's label (at most 14 characters, in capitals, set just off its line) shows when you zoom in.
- **Zones** are coloured regions that group related stations, from the `group` field in the [station file](/docs/station-file).
- The **legend** is a strip below the map, and the **minimap** shows where you are when you zoom in.

### Marking changes

A change is marked without relying on colour:

| Mark | Meaning | Look |
| --- | --- | --- |
| `+` | New | A second outline |
| `~` | Edited | A bar down the edge |
| `-` | Deleted | Dashed |

### Zooming

You can zoom from the whole repository to the lines that changed. A repository with more than 12 stations and two or more zones opens on **Full architecture**: one node per zone, which keeps the diagram readable. Click a zone, or **Open all zones**, to see its stations. Click a station to see its files and what changed in each.

### Before and After

The page can show the system as it was and as it is now.

### Moving dots

Dots run along the lines the PR touches, from the line's start to its end: lines crossed by changed code, lines the PR added (green dots) and lines it removed (red dots, in Before). With Before and After, the dots show the path as it was and as it is now. The **Flow** button in the toolbar turns them off, and they stay off when your system asks for reduced motion. At most 60 lines get dots.

### The Unowned zone

Files the PR changed that no station owns are gathered in the **Unowned** zone. It is a system zone: always red, with a dashed edge, at every zoom level and on the minimap. No other zone is drawn red.

Unowned files mean the station file has not caught up with the code. To fix that, give them an owner: see [Viewing a PR](/docs/viewing-a-pr#giving-unowned-files-an-owner).
