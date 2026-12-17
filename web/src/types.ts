// The shape of `diffora match -json`. Keep in sync with internal/prcheck/match/match.go.

export type Status = "A" | "M" | "D";

export interface Change {
  path: string;
  status: Status;
  /** Test code: listed apart, since it does not change what the system does. */
  test?: boolean;
}

export interface DiffLine {
  k: "add" | "del" | "ctx";
  s: string;
  o?: number;
  n?: number;
}

export interface Hunk {
  head: string;
  lines: DiffLine[];
}

/** One file's diff, from `diffora map`: three lines of context around each change. */
export interface FileDiff {
  add: number;
  del: number;
  binary?: boolean;
  truncated?: boolean;
  hunks: Hunk[];
}

/** A changed function and the test files that reference it directly. */
export interface Cover {
  file: string;
  def: string;
  /** The first changed line in it. */
  line: number;
  /** Where the function begins and ends, to colour its lines. Absent in a report from an older build. */
  start?: number;
  end?: number;
  tests?: string[];
  /** Same-file functions that call it and that the tests reference. */
  via?: string[];
}

/** File `a` uses file `b`: it imports it, or calls into it (`call`). */
export interface FileEdge {
  a: string;
  b: string;
  call?: boolean;
}

/** One step of the review route an LLM wrote: a piece of the change by intent. */
export interface Story {
  title: string;
  why: string;
  files: string[];
  stations?: string[];
}

/** Something to look at twice, pinned to `fn:path#name`, `path:line` or `path`. */
export interface Risk {
  title: string;
  text: string;
  at: string;
  path: string;
  name?: string;
  line?: number;
  source: string;
}

/** A question the reviewer has to settle, pinned like a risk. */
export interface Decision {
  question: string;
  context: string;
  at: string;
  path: string;
  name?: string;
  line?: number;
  source: string;
}

export interface Recommendation {
  verdict: "approve" | "discuss" | "changes";
  reason: string;
  source: string;
}

/** What an LLM concluded about the whole change. Only `diffora map` fills it. */
export interface Review {
  summary?: string;
  keyChanges?: string[];
  decisions?: Decision[];
  risks?: Risk[];
  recommendation?: Recommendation;
  by?: string;
}

export interface StationData {
  id: string;
  name: string;
  group?: string;
  outside: boolean;
  changes: Change[];
  /** The station's other code files, test files left out. */
  unchanged?: string[];
  /** A group drawn as one station. Set by deriveReport. */
  collapsed?: boolean;
  /** Ids of the stations inside a collapsed group. */
  members?: string[];
}

/** One reason a line is lit: a changed line, and the use that crosses it. */
export interface Why {
  kind: "caller" | "callee" | "package" | "import" | "untraced";
  def?: string;
  file: string;
  line: number;
  other?: string;
  otherLine?: number;
  symbol?: string;
}

export interface EdgeData {
  from: string;
  to: string;
  label?: string;
  lit?: boolean;
  why?: Why[];
  whyTotal?: number;
  /** solid, package, imported, declared, external, unproven, asserted or reversed. */
  status?: string;
  prov?: string;
  /** The line's status on the base commit; for a gap, any value means the code already had it. */
  before?: string;
  /** Set by parseReport: a line the code has and the station file lacks. */
  gap?: boolean;
  /** For a line between collapsed groups: how many station-to-station lines it stands for. */
  count?: number;
  /** Where the code shows a gap. */
  site?: { file: string; line: number; total: number };
}

/** A connection the code has that the station file does not list. */
export interface Gap {
  from: string;
  to: string;
  package?: boolean;
  reverse?: boolean;
  file?: string;
  line?: number;
  total?: number;
  lit?: boolean;
  /** The code already connected the two on the base commit. */
  before?: boolean;
  why?: Why[];
  whyTotal?: number;
}

export interface Loose {
  file: string;
  start: number;
  end: number;
}

export interface Ambiguous {
  change: Change;
  stations: string[];
}

/** One pull request of a stack, bottom first. */
export interface StackPR { number: number; title: string; state: "merged" | "open" | "closed"; current?: boolean }

/** A Conflict check against the base tip. checked is false when it could not run. */
export interface Conflicts {
  /** The base branch commit checked against. */
  tip: string;
  /** The same commit in reports saved before diffora #58 renamed it to tip; drafts on diffora.dev still hold it. */
  base?: string;
  checked: boolean;
  files?: ConflictFile[];
}

/** One file git cannot merge on its own. kind is git's conflict type: "contents", "binary", "modify/delete", ... */
export interface ConflictFile { path: string; kind: string; hunks?: ConflictHunk[] }

/** One stretch both sides changed: ours is the PR's lines, theirs the base branch's. */
export interface ConflictHunk { ours: string[]; theirs: string[] }

export interface Report {
  base: string;
  head: string;
  stations: StationData[];
  edges: EdgeData[];
  unowned: Change[];
  ambiguous: Ambiguous[];
  hidden: number;
  /** The hidden files: off the map, listed last in the Classic tab. */
  hiddenFiles?: Change[];
  total: number;
  /** Changed lines were followed to the lines they cross. */
  traced?: boolean;
  unlisted?: { from: string; to: string; why?: Why[]; total: number }[];
  untraced?: Why[];
  unattributed?: number;
  loose?: Loose[];
  /** The code was checked against the station file. */
  verified?: boolean;
  missing?: Gap[];
  covers?: Cover[];
  /** Diff text per changed file. Only `diffora map` fills it. */
  diffs?: Record<string, FileDiff>;
  /** What merging the PR into the base tip would leave to resolve. Only `diffora map` fills it. */
  conflicts?: Conflicts;
  /** The file-level graph around the changed code. Only `diffora map` fills it. */
  graph?: FileEdge[];
  /** The review route an LLM wrote. Only `diffora map` fills it. */
  stories?: Story[];
  /** The pull request this page is for. Only `diffora view` fills it. */
  pr?: { number: number; title: string; url?: string; base: string; head: string; sha?: string; stack?: StackPR[]; stackBase?: string };
  /** The base commit was scanned too, so `before` on lines says how connections changed. */
  beforeKnown?: boolean;
  /** The review file behind the route: where it lives. */
  tour?: { file?: string; edited?: boolean };
  /** The LLM's summary, risks and recommendation. */
  review?: Review;
  /** Text at the head of the changed files and the files in `graph`, so a file can be read in full. */
  files?: Record<string, string>;
  /** Every text file's line count at the head, for sizing the map. */
  lines?: Record<string, number>;
  /** A trimmed report: the changed files and the files one call or import away. */
  focus?: boolean;
  /** Every file is drawn as a row with its name, and a tile is only as big as its rows. Set by the page, not by the scan. */
  named?: boolean;
  /** Set by deriveReport: the report this one was made from. */
  full?: Report;
}
