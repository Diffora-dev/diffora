# diffora-web: the PR map page

Reads the output of `diffora match -json` and draws it as a transit-style map: a route panel on the left, the network map on the right.

- **Route panel:** an overview, then one stop per touched station (top to bottom, left to right on the map), then "Files no station owns" if there are any. Next / Back (or clicking a stop) flies the camera to that station and shows its changed files. Clicking a station on the map opens its details: files, status, and connections.
- **Map:** zones, stations, then files, zooming in. Each station's `group` is a coloured zone; zones sit in an aligned grid (4 zones: 2 and 2) and stations are tiles inside them. File boxes have one fixed size and a tile grows to hold its files (at least 300×200; tiles in a zone row share a height, in a column a width). Zoom in and a tile shows its files: changed files as labelled boxes (green new, purple test, red outline when a changed method has no test), the rest as equal grey boxes (size says nothing about importance, so there is no line count). Roads between tiles: the lines this PR crosses in orange, all others grey under the tiles; hovering a station raises its roads. Files no station owns get a tile in an "Unowned" zone. Code: `zones-layout.ts` (pure layout), `zones.ts` (the SVG view and camera).
- **File overlay:** click a file box. The file pane shows the diff only or the whole file with the diff merged in, unified or split, with a "changed methods" strip that jumps to a method and says whether a test reaches it. Beside it, the files that use it and that it uses (`graph` in the report); click one to open it, Back to return. Either pane can Expand to fill the overlay. Code: `filerows.ts` (pure rows), `overlay.ts`. Full text and the graph come from `diffora map` (`files`, `graph`); a report without them shows a note instead.
- **Controls:** drag to move, scroll or pinch to zoom, double-click to zoom in, +/- and arrow keys once the map has focus (Tab to it), Tab on to each station and Enter to open it, a target button that frames the changes, and a fit button.

Fonts: the page uses IBM Plex when it is installed and falls back to the system font. It never loads fonts from a CDN, so opening a report makes no network request.

## Lines

When the report comes from a scan (`diffora match -json` with tracing and checking, the default), the page draws more than stations:

- **Lit lines:** with `traced`, only the lines the changed code crosses are orange. Stations one hop from a lit line are "next to a change"; the rest stay dim. Without `traced` it falls back to every line at a touched station.
- **Line styles** (`status` on each edge): solid when the code backs the line; dashed when it does not (imported but unused, outside service, unproven, asserted); dashed amber for "declared in a package.json but never imported, may be a leftover"; red when the code uses it the other way round; dotted for a **missing line** (the code has it, the station file does not).
- **Missing lines:** hidden until the changed code crosses one, or the "Missing lines (n)" toggle is on. They are always listed in the side panel when crossed.
- **Side panel:** a "Lines this change crosses" stop lists each lit line with the file, line and use behind it, then the crossings with no line in the file, the uses that could not be traced, and the changed lines outside any function.

`testdata/traced-sample.json` is a made-up report with every style.

## Groups

On a map with groups, the "Groups" view (the default once there are more than 14 stations) draws each group that holds no change as one station, "Domain (4)". Lines between its stations disappear, and lines to other stations merge into one ("3 lines"). A group with a changed station stays open. Click a folded group to see its stations and open it, or use "Collapse <group>" on any station. "All stations" opens every group; "Changes + neighbors" keeps only the changed stations and what a crossed line reaches. Without groups in the station file, the view stays as before.

## Build and test

```
npm install
npm run build       # dist/template.html (one file, data placeholder) + dist/demo-*.html
npm run typecheck
npm test            # model logic, plain node:test
```

Open `dist/demo-acme-sample.html` to see a map. Open `dist/template.html` to get a drop zone: drop a `diffora match -json` file onto it.

## Embedding a report

`dist/template.html` is self-contained (CSS and JS inline). Replace the text `__DIFFORA_DATA__` inside `<script id="diffora-data" type="application/json">` with the report JSON, escaping every `<` as `\u003c` so no text in it (`</script>`, `<!--<script>`) can end or confuse the script tag. JSON reads `\u003c` back as `<`. `build.mjs` does exactly this for the demo pages (`src/embed.ts`), and Go's `json.Marshal` already writes `<` this way.

## Notes

- All text from the report is inserted with `textContent`, never `innerHTML`.
- `testdata/*.json` are made-up samples (the station names come from a real repo, the file paths do not).

## Zones

Stations with a `group` are drawn inside a colored zone. Each group is an ELK partition, so a group fills its own run of columns and zones never overlap. Groups run left to right in order of first appearance in the station file; ungrouped stations come last. A zone is the padded box around its stations. (ELK's compound-node layout was tried first and produced overlapping stations, so it is not used.)
