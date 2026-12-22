import {
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { Highlight, hitWords } from "./Highlight";
import {
  api,
  day,
  left,
  searchStream,
  size,
  speed,
  when,
  type Hit,
  type Me,
  type Task,
} from "./api";
import {
  NewDialog,
  RemoveDialog,
  ScheduleDialog,
  type Removal,
} from "./Dialogs";
import { SearchSettings, type SearchTab } from "./Search";
import { PortDialog } from "./Port";
import { SpeedDialog } from "./Speed";
import { confirm, embedded, openInFiles, report, toast } from "./host";
import { t } from "./i18n";
import {
  Bar,
  Button,
  cn,
  Dot,
  EmptyState,
  Icon,
  ICON,
  IconButton,
  Spinner,
} from "./ui";

/** What the left menu shows: downloads in one state, the search, or the downloads saved to one folder */
type View =
  "all" | "now" | "paused" | "done" | "fail" | "sched" | "planned" | "search";
const STATES = ["now", "paused", "done", "fail"] as const;
const PLANS = ["sched", "planned"] as const;

const STATE: Record<
  Task["state"],
  { name: string; tone: "accent" | "ok" | "bad" | "mute" }
> = {
  run: { name: t`Downloading`, tone: "accent" },
  meta: { name: t`Getting details`, tone: "accent" },
  wait: { name: t`Queued`, tone: "mute" },
  paused: { name: t`Paused`, tone: "mute" },
  seed: { name: t`Seeding`, tone: "ok" },
  done: { name: t`Completed`, tone: "ok" },
  fail: { name: t`Failed`, tone: "bad" },
  sched: { name: t`Scheduled`, tone: "mute" },
  held: { name: t`Waiting for download hours`, tone: "mute" }, // paused outside the download hours set in Settings
};
/** A state a click moves a download to, and the states it moves from */
type Want = { state: Task["state"]; from: Task["state"][]; until: number };
const WANT: Record<string, Omit<Want, "until">> = {
  pause: { state: "paused", from: ["run", "wait", "meta", "held"] },
  resume: { state: "wait", from: ["paused", "held"] },
  start: { state: "wait", from: ["sched"] },
};
const finished = (s: Task["state"]) =>
  s === "done" || s === "fail" || s === "seed";

/** Which downloads a view shows */
const inView = (v: View, x: Task) =>
  v === "all" ||
  (v === "now" &&
    (x.state === "run" ||
      x.state === "wait" ||
      x.state === "meta" ||
      x.state === "held")) ||
  (v === "paused" && x.state === "paused") ||
  (v === "done" && (x.state === "done" || x.state === "seed")) ||
  (v === "fail" && x.state === "fail") ||
  (v === "sched" && x.state === "sched") ||
  (v === "planned" &&
    !!x.planned &&
    (x.state === "done" || x.state === "seed"));

// a reload stays on the menu chosen (kept in the address and, since YesNAS may reload the frame without it, for the tab's session); first visit opens on what is downloading
const VIEWS: readonly string[] = [...STATES, ...PLANS, "search"];
const viewOf = (): View => {
  let v = new URLSearchParams(location.hash.slice(1)).get("tab");
  if (!v)
    try {
      v = sessionStorage.getItem("view");
    } catch {
      /* storage may be blocked */
    }
  return v && VIEWS.includes(v) ? (v as View) : "now";
};

export function App() {
  const [view, setViewState] = useState<View>(viewOf);
  const setView = (v: View) => {
    history.replaceState(null, "", `#tab=${v}`);
    try {
      sessionStorage.setItem("view", v);
    } catch {
      /* storage may be blocked */
    }
    setViewState(v);
  };
  const [me, setMe] = useState<Me>();
  const [got, setTasks] = useState<Task[]>();
  // what a click asked for, shown at once until the download engine catches up
  const [want, setWant] = useState<Record<string, Want>>({});
  const tasks = useMemo(
    () =>
      got?.map((x) => {
        const w = want[x.id];
        return w && Date.now() < w.until && w.from.includes(x.state)
          ? { ...x, state: w.state, down: 0, up: 0 }
          : x;
      }),
    [got, want],
  );
  const mark = useCallback((ids: string[], what: string) => {
    const w = WANT[what];
    if (w)
      setWant((o) => ({
        ...o,
        ...Object.fromEntries(
          ids.map((id) => [id, { ...w, until: Date.now() + 20000 }]),
        ),
      }));
  }, []);
  const [adding, setAdding] = useState<string[] | null>(null);
  // the search results added as downloads: adding one keeps the search on screen and marks the result
  const [grabbed, setGrabbed] = useState<string | null>(null);
  const [added, setAdded] = useState<ReadonlySet<string>>(new Set());
  const [err, setErr] = useState("");

  const load = useCallback(async () => {
    try {
      const r = await api<{ tasks: Task[] }>("tasks");
      setTasks(r.tasks);
      setErr("");
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);
  useEffect(() => {
    void api<Me>(
      `me?lang=${document.documentElement.lang.startsWith("zh") ? "zh" : "en"}`,
    ).then(setMe, () => {});
    void load();
    const id = setInterval(
      () => document.visibilityState === "visible" && void load(),
      2000,
    );
    return () => clearInterval(id);
  }, [load]);

  const list = tasks ?? [];
  // the box at the top: typing narrows the downloads shown, Enter searches for resources
  const [q, setQ] = useState("");
  const [asked, setAsked] = useState({ q: "", n: 0 }); // the last search, and a count that starts it again
  const [has, setHas] = useState(false); // there is somewhere to search
  useEffect(() => setHas(me?.sources ?? false), [me]);
  const [editing, setEditing] = useState<SearchTab | null>(null); // the Search settings dialog, open at this tab
  const [setup, setSetup] = useState(false); // the Settings menu at the bottom of the left menu
  const [speedOpen, setSpeedOpen] = useState(false);
  const [portOpen, setPortOpen] = useState(false);
  const pick = (v: View) => {
    if (q && q === asked.q) setQ(""); // the search's words don't narrow the downloads
    setView(v);
  };
  const ask = () => (
    setAsked((a) => ({ q: q.trim(), n: a.n + 1 })),
    setView("search")
  );
  const words = view === "search" ? "" : q.trim();
  // every word must be in the name, in any order, ignoring case
  const rows = list.filter(
    (x) =>
      inView(view, x) &&
      hitWords(words).every((w) => x.name.toLowerCase().includes(w)),
  );
  const title =
    view === "search" ? t`Search@tab` : NAV[view as keyof typeof NAV].name;
  const label =
    "mt-5 mb-1 flex h-7 items-center px-3 text-xs text-mute max-md:hidden";
  return (
    <main className="flex min-h-svh pt-[var(--inset,0px)] max-md:flex-col">
      {/* the menu runs down the left edge like the other YesNAS apps': gray rows, the chosen one on a soft gray */}
      <nav
        aria-label={t`Downloads`}
        className="w-60 shrink-0 border-edge bg-rail px-4 pt-4 pb-6 md:flex md:flex-col md:px-5 text-sm max-md:flex max-md:w-full max-md:gap-1 max-md:overflow-x-auto max-md:border-b max-md:[scrollbar-width:none] max-md:pt-2 max-md:pb-2 md:sticky md:top-[var(--inset,0px)] md:h-[calc(100svh-var(--inset,0px))] md:overflow-y-auto md:border-r"
      >
        <div className="flex flex-col gap-1 max-md:contents">
          {STATES.map((v) => (
            <NavItem
              key={v}
              active={view === v}
              icon={NAV[v].icon}
              name={NAV[v].name}
              count={tasks && list.filter((x) => inView(v, x)).length}
              onClick={() => pick(v)}
            />
          ))}
        </div>
        <div className={label}>{t`Scheduled downloads`}</div>
        <div className="flex flex-col gap-1 max-md:contents">
          {PLANS.map((v) => (
            <NavItem
              key={v}
              active={view === v}
              icon={NAV[v].icon}
              name={NAV[v].name}
              count={tasks && list.filter((x) => inView(v, x)).length}
              onClick={() => pick(v)}
            />
          ))}
        </div>
        {/* where resources are searched: only admins can change it */}
        {me?.admin && (
          <div className="relative md:mt-auto max-md:ml-auto max-md:shrink-0">
            <NavItem
              active={setup}
              icon={ICON.sliders}
              name={t`Settings`}
              onClick={() => setSetup(!setup)}
            />
            {setup && (
              <>
                <div
                  className="fixed inset-0 z-20"
                  onClick={() => setSetup(false)}
                />
                <div
                  role="menu"
                  className="panel absolute bottom-full left-0 z-30 mb-1 w-full min-w-40 rounded-lg border border-edge p-1 text-[13px] shadow-lg max-md:top-full max-md:right-0 max-md:bottom-auto max-md:left-auto max-md:mt-1 max-md:mb-0"
                >
                  {[
                    { label: t`Download speed`, go: () => setSpeedOpen(true) },
                    {
                      label: t`Search settings`,
                      go: () => setEditing("sources"),
                    },
                    { label: t`BT port`, go: () => setPortOpen(true) },
                  ].map((a) => (
                    <button
                      key={a.label}
                      type="button"
                      role="menuitem"
                      onClick={() => (setSetup(false), a.go())}
                      className="flex h-8 w-full items-center rounded-md px-2.5 text-left transition-colors hover:bg-tint/[0.06]"
                    >
                      {a.label}
                    </button>
                  ))}
                </div>
              </>
            )}
          </div>
        )}
      </nav>
      <div className="min-w-0 flex-1">
        {/* the bar above the content: what is shown and how many on the left, the box and actions on the right */}
        <div className="flex min-h-14 flex-wrap items-center gap-x-4 gap-y-2 border-b border-edge px-8 py-2.5 max-md:px-4">
          {/* the same title as the album's inside YesNAS: 24px semibold, the count small and gray beside it */}
          <div className="flex min-w-0 items-baseline gap-3">
            <h1 className="max-w-64 truncate text-[20px] leading-tight font-semibold tracking-tight md:text-[24px]">
              {title}
            </h1>
            {view !== "search" && (
              <span className="text-[13px] text-sub tabular-nums">
                {rows.length}
              </span>
            )}
          </div>
          <form
            className="relative ml-auto w-80 max-md:order-last max-md:w-full"
            onSubmit={(e) => (e.preventDefault(), ask())}
          >
            <Icon
              d={ICON.search}
              size={14}
              stroke={2}
              className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-mute"
            />
            <input
              type="search"
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder={t`Filter downloads, or press Enter to search resources`}
              aria-label={t`Search`}
              spellCheck={false}
              className="field h-8 w-full pl-8 text-[13px]"
            />
          </form>
          <div className="flex items-center gap-2 max-md:ml-auto">
            <Button
              size="sm"
              icon={ICON.search}
              disabled={!q.trim()}
              onClick={ask}
            >
              {t`Search`}
            </Button>
            <Button
              size="sm"
              icon={ICON.plus}
              onClick={() => setAdding([])}
            >
              {t`New download`}
            </Button>
          </div>
        </div>
        {view !== "search" && (
          <TaskList
            tasks={tasks}
            rows={rows}
            view={view}
            words={words}
            err={err}
            me={me}
            reload={load}
            mark={mark}
            onAdd={() => setAdding([])}
          />
        )}
        {/* kept mounted, so the search and its results are still there after looking at the downloads */}
        <div
          hidden={view !== "search"}
          className="px-8 py-6 max-md:px-4 max-md:py-4"
        >
          <section className="card overflow-hidden">
            <SearchView
              q={asked.q}
              n={asked.n}
              me={me}
              has={has}
              added={added}
              onSources={() => setEditing("sources")}
              onSites={() => setEditing("sites")}
              onGrab={(link) => (setGrabbed(link), setAdding([link]))}
            />
          </section>
        </div>
      </div>
      <SearchSettings
        tab={editing}
        onTab={setEditing}
        onClose={() => setEditing(null)}
        onSaved={(n) => (setHas(n > 0), toast(t`Settings saved`, "ok"))}
      />
      <PortDialog open={portOpen} onClose={() => setPortOpen(false)} />
      <SpeedDialog
        open={speedOpen}
        onClose={() => setSpeedOpen(false)}
        onSaved={() => (setSpeedOpen(false), toast(t`Settings saved`, "ok"))}
      />
      <NewDialog
        open={adding !== null}
        links={adding ?? []}
        dir={me?.dir ?? ""}
        onClose={() => (setAdding(null), setGrabbed(null))}
        onAdded={(dir, n, later) => {
          setAdding(null);
          if (me) setMe({ ...me, dir });
          if (grabbed) setAdded((s) => new Set(s).add(grabbed));
          else pick(later ? "sched" : "now"); // where the new downloads are
          setGrabbed(null);
          toast(n === 1 ? t`Download added` : t`Added ${n} downloads`);
          void load();
        }}
      />
    </main>
  );
}

/** The list's columns: name, size, status, time, actions; fewer on narrow screens */
// one grid for the whole list, each row a subgrid of it, so a column is as wide as its widest value and
// size, progress, speed and time sit together on the right; the name gets the rest
const ROW =
  "col-span-full grid grid-cols-subgrid items-center px-8 max-md:px-4";
const GRID =
  "grid grid-cols-[minmax(0,1fr)_auto] gap-x-6 lg:gap-x-10 md:grid-cols-[minmax(0,1fr)_max-content_160px_max-content]";
// the last track also holds the row's right padding (2rem), so it is that much wider than the time it shows
const COLS = `${GRID} lg:grid-cols-[minmax(0,1fr)_max-content_max-content_168px]`;
// paused ones move at no speed and have no time left, so those columns go
const COLS_PAUSED = `${GRID} lg:grid-cols-[minmax(0,1fr)_max-content_160px_max-content]`;
const COLS_NOW = `${GRID} lg:grid-cols-[minmax(0,1fr)_max-content_160px_72px_160px]`;

/** A finished download can be opened in Files, when this runs inside YesNAS */
const opens = (x: Task) =>
  embedded && !!x.path && (x.state === "done" || x.state === "seed");

/** The downloads of one view, below the bar that names it */
function TaskList({
  tasks,
  rows,
  view,
  words,
  err,
  me,
  reload,
  mark,
  onAdd,
}: {
  tasks?: Task[];
  rows: Task[];
  view: View;
  words: string;
  err: string;
  me?: Me;
  reload: () => Promise<void>;
  mark: (ids: string[], what: string) => void;
  onAdd: () => void;
}) {
  const [removing, setRemoving] = useState<Removal | null>(null);
  const [timing, setTiming] = useState<Task[] | null>(null);
  const [more, setMore] = useState(false);
  const [menuOf, setMenuOf] = useState<string | null>(null); // the row whose menu is open
  const [sel, setSel] = useState<ReadonlySet<string>>(new Set());
  const picked = rows.filter((x) => sel.has(x.id)); // what is ticked among the rows shown; ticks on rows filtered away don't count
  const picking = picked.length > 0;
  // what can be done to the ticked downloads besides removing; only what fits at least one of them
  const acts = [
    {
      label: t`Start download`,
      d: ICON.download,
      of: picked.filter((x) => x.state === "sched"),
      go: (l: Task[]) => batch(l, "start"),
    },
    {
      label: t`Pause`,
      d: ICON.pause,
      of: picked.filter(
        (x) =>
          x.state === "run" ||
          x.state === "wait" ||
          x.state === "meta" ||
          x.state === "held",
      ),
      go: (l: Task[]) => batch(l, "pause"),
    },
    {
      label: t`Resume`,
      d: ICON.play,
      of: picked.filter((x) => x.state === "paused"),
      go: (l: Task[]) => batch(l, "resume"),
    },
    {
      label: t`Schedule download`,
      d: ICON.clock,
      of: picked.filter((x) => !finished(x.state)),
      go: (l: Task[]) => setTiming(l),
    },
  ].filter((m) => m.of.length > 0);
  const live = view === "now" || view === "paused"; // progress, speed and time left each in a column
  const still = view === "paused";
  const cols = still ? COLS_PAUSED : live ? COLS_NOW : COLS;
  const tick = (id: string, on: boolean) =>
    setSel((s) => {
      const n = new Set(s);
      if (on) n.add(id);
      else n.delete(id);
      return n;
    });
  const act = async (x: Task, what: string) => {
    mark([x.id], what);
    await report([x.name], what, () => api(`tasks/${x.id}/${what}`, { method: "POST" }));
    await reload();
  };
  const batch = async (list: Task[], what: string) => {
    mark(
      list.map((x) => x.id),
      what,
    );
    await report(
      list.map((x) => x.name),
      what,
      (i) => api(`tasks/${list[i].id}/${what}`, { method: "POST" }),
    );
    await reload();
  };
  const drop = async (list: Task[], files: boolean) => {
    await report(
      list.map((x) => x.name),
      files ? "removeFiles" : "remove",
      (i) =>
        api(`tasks/${list[i].id}${files ? "?files=1" : ""}`, {
          method: "DELETE",
        }),
    );
    setSel(new Set());
    await reload();
  };
  // one download or all the ticked ones; unfinished ones lose their partial files by default
  const remove = async (list: Task[]) => {
    const title =
      list.length === 1
        ? t`Remove download?`
        : t`Remove ${list.length} downloads?`;
    const desc = list.length === 1 ? list[0].name : undefined;
    if (!embedded)
      return setRemoving({
        title,
        desc,
        urls: list.map((x) => `tasks/${x.id}`),
        check: true,
        files: list.every((x) => x.state !== "done" && x.state !== "seed"),
      });
    const a = await confirm({
      title,
      desc,
      confirmText: t`Remove`,
      checkText: t`Also delete the downloaded files`,
      danger: true,
    });
    if (a.ok) await drop(list, !!a.checked);
  };
  return (
    <>
      {!tasks ? (
        <div className="flex justify-center py-16 text-sub">
          {err ? (
            <span className="text-[13px]">{err}</span>
          ) : (
            <Spinner size={20} />
          )}
        </div>
      ) : rows.length === 0 ? (
        <EmptyState
          icon={
            words
              ? ICON.search
              : view === "all"
                ? ICON.download
                : NAV[view as Menu].icon
          }
          title={words ? t`No downloads match` : EMPTY[view as Menu].title}
          desc={
            words
              ? t`Press Enter to search resources for it.`
              : EMPTY[view as Menu].desc
          }
          action={
            !words && (view === "now" || view === "sched") ? (
              <Button onClick={onAdd}>{t`New download`}</Button>
            ) : undefined
          }
        />
      ) : (
        <div role="table" className={cn(cols, "text-sm")}>
          {picking ? (
            // while downloads are ticked the header row turns into what can be done with them
            <div
              role="row"
              className={cn(
                ROW,
                "sticky top-[var(--inset,0px)] z-10 h-12 border-b border-edge bg-canvas text-sm",
              )}
            >
              <div className="col-span-full flex items-center gap-3">
                <Check
                  on={picked.length === rows.length}
                  part
                  label={t`Select all`}
                  onChange={(on) =>
                    setSel(new Set(on ? rows.map((x) => x.id) : []))
                  }
                />
                <span className="tabular-nums">{t`${picked.length} selected`}</span>
                <span className="ml-auto flex items-center gap-5">
                  <span className="relative">
                    {acts.length > 0 && (
                      <button
                        type="button"
                        aria-haspopup="menu"
                        aria-expanded={more}
                        className="flex items-center gap-1 transition-colors hover:text-ink"
                        onClick={() => setMore(!more)}
                      >
                        {t`More actions`}
                        <Icon
                          d={ICON.chevronDown}
                          size={14}
                          stroke={2}
                          className="text-mute"
                        />
                      </button>
                    )}
                    {more && (
                      <>
                        <div
                          className="fixed inset-0 z-20"
                          onClick={() => setMore(false)}
                        />
                        <div
                          role="menu"
                          className="panel absolute top-full right-0 z-30 mt-2 w-40 rounded-lg border border-edge p-1 text-[13px] shadow-lg"
                        >
                          {acts.map((m) => (
                            <button
                              key={m.label}
                              type="button"
                              role="menuitem"
                              onClick={() => (setMore(false), void m.go(m.of))}
                              className="flex h-8 w-full items-center gap-2.5 rounded-md px-2.5 text-left transition-colors hover:bg-tint/[0.06] disabled:pointer-events-none disabled:opacity-40"
                            >
                              <Icon d={m.d} size={15} className="text-sub" />
                              {m.label}
                            </button>
                          ))}
                        </div>
                      </>
                    )}
                  </span>
                  <button
                    type="button"
                    className="text-red-300 transition-colors hover:text-red-200"
                    onClick={() => void remove(picked)}
                  >
                    {t`Remove`}
                  </button>
                  <IconButton
                    label={t`Cancel`}
                    d={ICON.close}
                    onClick={() => setSel(new Set())}
                  />
                </span>
              </div>
            </div>
          ) : (
            <div
              role="row"
              className={cn(
                ROW,
                "h-12 border-b border-edge text-xs text-mute max-md:hidden",
              )}
            >
              <span className="flex items-center gap-3">
                <Check
                  on={false}
                  label={t`Select all`}
                  onChange={() => setSel(new Set(rows.map((x) => x.id)))}
                />
                {t`Name`}
              </span>
              <span className="text-right max-md:hidden">{t`Size`}</span>
              <span className="max-md:hidden">
                {live ? t`Progress` : t`Status`}
              </span>
              {live && !still && (
                <span className="max-lg:hidden">{t`Speed`}</span>
              )}
              {/* the last column holds the time and, under the pointer, the row's buttons, so it has no heading */}
              <span />
            </div>
          )}
          {rows.map((x) => {
            const s = STATE[x.state];
            const pct = x.total ? Math.floor((x.done / x.total) * 100) : 0;
            const going = !finished(x.state);
            const rate =
              x.state === "run"
                ? `↓ ${speed(x.down)}`
                : x.state === "seed"
                  ? `↑ ${speed(x.up)}`
                  : "";
            // rows stay one line: the folder shows when the pointer rests on the name; a second line only for an error or someone else's download
            const sub =
              x.state === "fail" && x.error
                ? x.error
                : me?.admin && x.owner !== me.name
                  ? x.owner
                  : "";
            return (
              <div
                key={x.id}
                role="row"
                onClick={(e) =>
                  !(e.target as HTMLElement).closest(
                    "button,a,input,[data-shield]",
                  ) && tick(x.id, !sel.has(x.id))
                }
                className={cn(
                  ROW,
                  "group min-h-12 cursor-default select-none border-b border-edge py-1.5 transition-colors hover:bg-tint/[0.025]",
                  sel.has(x.id) && "bg-accent/[0.06] hover:bg-accent/[0.08]",
                )}
              >
                <div className="flex min-w-0 items-center gap-3">
                  {/* the kind of download; under the pointer, or once anything is ticked, a box to tick it */}
                  <span className="relative grid size-4 shrink-0 place-items-center">
                    <Icon
                      d={x.kind === "bt" ? ICON.magnet : ICON.link}
                      size={15}
                      className={cn(
                        "text-mute",
                        picking
                          ? "hidden"
                          : "group-hover:hidden group-focus-within:hidden [@media(hover:none)]:hidden",
                      )}
                    />
                    <Check
                      on={sel.has(x.id)}
                      label={x.name}
                      className={cn(
                        "absolute inset-0",
                        !picking &&
                          "hidden group-hover:block group-focus-within:block [@media(hover:none)]:block",
                      )}
                      onChange={(on) => tick(x.id, on)}
                    />
                  </span>
                  <div className="min-w-0">
                    <NameTip name={x.name}>
                      {opens(x) ? (
                        <button
                          type="button"
                          title=""
                          className="block max-w-full truncate text-left hover:underline"
                          onClick={() => openInFiles(x.path!)}
                        >
                          <Highlight text={x.name} q={words} />
                        </button>
                      ) : (
                        <div title="" className="truncate">
                          <Highlight text={x.name} q={words} />
                        </div>
                      )}
                    </NameTip>
                    {
                      <div
                        className={cn(
                          "mt-0.5 truncate text-xs",
                          x.state === "fail" ? "text-red-300" : "text-sub",
                          !sub && "md:hidden",
                        )}
                        title={x.error}
                      >
                        <span className="md:hidden">
                          {[
                            x.state === "fail"
                              ? ""
                              : s.name +
                                (x.state === "sched"
                                  ? ` ${when(x.at)}`
                                  : going && x.total > 0
                                    ? ` ${pct}%`
                                    : ""),
                            x.total ? size(x.total) : "",
                            sub,
                          ]
                            .filter(Boolean)
                            .join(" · ")}
                        </span>
                        <span className="max-md:hidden">{sub}</span>
                      </div>
                    }
                  </div>
                </div>
                <span className="text-right text-[13px] text-sub tabular-nums max-md:hidden">
                  {x.total ? size(x.total) : ""}
                </span>
                <div className="text-[13px] whitespace-nowrap text-sub max-md:hidden">
                  <span className="flex items-center gap-2">
                    {!live && <Dot tone={s.tone} />}
                    {s.name}
                    {x.state === "sched" && (
                      <span className="text-xs tabular-nums lg:hidden">
                        {when(x.at)}
                      </span>
                    )}
                    {rate && (
                      <span
                        className={cn("font-mono text-xs", live && "lg:hidden")}
                      >
                        {rate}
                      </span>
                    )}
                    {going && x.state !== "sched" && (x.total > 0 || live) && (
                      <span className="ml-auto text-xs tabular-nums">
                        {pct}%
                      </span>
                    )}
                  </span>
                  {going && x.state !== "sched" && (
                    <Bar
                      pct={pct}
                      tone={
                        x.state === "run" || x.state === "meta"
                          ? "bg-accent"
                          : "bg-mute"
                      }
                      className="mt-1.5"
                    />
                  )}
                </div>
                {live && !still && (
                  <span
                    className={cn(
                      "text-[13px] whitespace-nowrap tabular-nums max-lg:hidden",
                      x.state === "run" && x.down
                        ? "font-medium text-ink"
                        : "text-sub",
                    )}
                  >
                    {x.state === "paused"
                      ? "—"
                      : x.down
                        ? speed(x.down)
                        : "0 B/s"}
                  </span>
                )}
                {/* the last cell shows the time, starting right after the column before it; under the pointer (always on touch screens) the row's buttons take its place, also from the left */}
                <div
                  className={cn(
                    "relative flex min-h-9 items-center justify-end",
                    !still && "lg:justify-start",
                  )}
                >
                  {!still && (
                    <span
                      className={cn(
                        "text-[13px] whitespace-nowrap text-sub tabular-nums transition-opacity max-lg:hidden group-focus-within:opacity-0 group-hover:opacity-0 [@media(hover:none)]:opacity-0",
                        menuOf === x.id && "opacity-0",
                      )}
                    >
                      {live && !(x.state === "run" && x.down)
                        ? "—"
                        : x.state === "sched"
                          ? when(x.at)
                          : x.state === "run" && x.down
                            ? left((x.total - x.done) / x.down)
                            : finished(x.state)
                              ? when(x.ended)
                              : ""}
                    </span>
                  )}
                  {/* the one thing most likely wanted stays a button; the rest go in a menu. Shown on the row under the pointer, always on touch screens */}
                  <div
                    className={cn(
                      "flex justify-end gap-0.5 transition-opacity group-focus-within:pointer-events-auto group-focus-within:opacity-100 group-hover:pointer-events-auto group-hover:opacity-100 md:pointer-events-none md:opacity-0 [@media(hover:none)]:pointer-events-auto [@media(hover:none)]:opacity-100",
                      !still &&
                        "lg:absolute lg:inset-y-0 lg:left-0 lg:items-center lg:justify-start",
                      menuOf === x.id &&
                        "md:pointer-events-auto md:opacity-100",
                    )}
                  >
                    {(() => {
                      const acts = [
                        (x.state === "run" ||
                          x.state === "wait" ||
                          x.state === "meta" ||
                          x.state === "held") && {
                          label: t`Pause`,
                          d: ICON.pause,
                          go: () => void act(x, "pause"),
                        },
                        x.state === "paused" && {
                          label: t`Resume`,
                          d: ICON.play,
                          go: () => void act(x, "resume"),
                        },
                        x.state === "sched" && {
                          label: t`Start now`,
                          d: ICON.play,
                          go: () => void act(x, "start"),
                        },
                        x.state === "fail" && {
                          label: t`Retry`,
                          d: ICON.refresh,
                          go: () => void act(x, "retry"),
                        },
                        opens(x) && {
                          label: t`Show in folder`,
                          d: ICON.folder,
                          go: () => openInFiles(x.path!, true),
                        },
                        going && {
                          label:
                            x.state === "sched"
                              ? t`Change time`
                              : t`Schedule download`,
                          d: ICON.clock,
                          go: () => setTiming([x]),
                        },
                        {
                          label: t`Remove`,
                          d: ICON.trash,
                          danger: true,
                          go: () => void remove([x]),
                        },
                      ].filter((a) => !!a) as {
                        label: string;
                        d: string;
                        danger?: boolean;
                        go: () => void;
                      }[];
                      // two fit as buttons; with more, the first stays and the rest go behind "…"
                      const shown = acts.length > 2 ? acts.slice(0, 1) : acts;
                      const rest = acts.length > 2 ? acts.slice(1) : [];
                      return (
                        <>
                          {shown.map((a) => (
                            <IconButton
                              key={a.label}
                              label={a.label}
                              d={a.d}
                              danger={a.danger}
                              onClick={a.go}
                            />
                          ))}
                          {rest.length > 0 && (
                            <span className="relative">
                              <IconButton
                                label={t`More actions`}
                                d={ICON.more}
                                onClick={() =>
                                  setMenuOf(menuOf === x.id ? null : x.id)
                                }
                              />
                              {menuOf === x.id && (
                                <>
                                  <div
                                    data-shield
                                    className="fixed inset-0 z-20"
                                    onClick={() => setMenuOf(null)}
                                  />
                                  <div
                                    role="menu"
                                    className="panel absolute top-full right-0 z-30 mt-1 w-40 rounded-lg border border-edge p-1 text-[13px] shadow-lg"
                                  >
                                    {rest.map((a) => (
                                      <button
                                        key={a.label}
                                        type="button"
                                        role="menuitem"
                                        onClick={() => (
                                          setMenuOf(null),
                                          a.go()
                                        )}
                                        className={cn(
                                          "flex h-8 w-full items-center gap-2.5 rounded-md px-2.5 text-left transition-colors hover:bg-tint/[0.06]",
                                          a.danger && "text-red-300",
                                        )}
                                      >
                                        <Icon
                                          d={a.d}
                                          size={15}
                                          className={
                                            a.danger
                                              ? "text-red-300"
                                              : "text-sub"
                                          }
                                        />
                                        {a.label}
                                      </button>
                                    ))}
                                  </div>
                                </>
                              )}
                            </span>
                          )}
                        </>
                      );
                    })()}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
      <ScheduleDialog
        tasks={timing}
        onClose={() => setTiming(null)}
        onDone={() => (setTiming(null), void reload())}
      />
      <RemoveDialog
        item={removing}
        onClose={() => setRemoving(null)}
        onRemove={async (files) => {
          const ids = new Set(
            removing!.urls.map((u) => u.slice(u.lastIndexOf("/") + 1)),
          );
          setRemoving(null);
          await drop(
            rows.filter((x) => ids.has(x.id)),
            files,
          );
        }}
      />
    </>
  );
}

const SHOWN = 300;

/** A tick box drawn like the one in the new download dialog; part shows a dash when only some are ticked */
function Check({
  on,
  part,
  label,
  className,
  onChange,
}: {
  on: boolean;
  part?: boolean;
  label: string;
  className?: string;
  onChange: (on: boolean) => void;
}) {
  return (
    <span className={cn("relative size-4 shrink-0", className)}>
      <input
        type="checkbox"
        aria-label={label}
        checked={on}
        onChange={(e) => onChange(e.target.checked)}
        className={cn(
          "peer block size-4 cursor-pointer appearance-none rounded border border-dash bg-field transition-colors checked:border-accent checked:bg-accent",
          part && "border-accent bg-accent",
        )}
      />
      <Icon
        d={on || !part ? ICON.check : "M6 12h12"}
        size={12}
        stroke={3}
        className={cn(
          "pointer-events-none absolute inset-0 m-auto text-white",
          on || part ? "opacity-100" : "opacity-0",
        )}
      />
    </span>
  );
}

/** Resources found for q, from the bar above; each new n searches again */
function SearchView({
  q,
  n,
  me,
  has,
  added,
  onSources,
  onSites,
  onGrab,
}: {
  q: string;
  n: number;
  me?: Me;
  has: boolean;
  added: ReadonlySet<string>;
  onSources: () => void;
  onSites: () => void;
  onGrab: (link: string) => void;
}) {
  const [hits, setHits] = useState<Hit[] | null>(null);
  const [failed, setFailed] = useState<string[]>([]);
  const [prog, setProg] = useState<{ done: number; total: number } | null>(
    null,
  );
  const [err, setErr] = useState("");
  // the search sources have no sites to search: nothing was asked
  const [noSites, setNoSites] = useState(false);
  const [hidden, setHidden] = useState(0); // results the content filter left out
  const run = useRef<AbortController | null>(null);
  useEffect(() => () => run.current?.abort(), []);
  useEffect(() => void go(), [n]);
  const busy = !!prog && prog.done < prog.total;
  const go = async () => {
    if (!q.trim() || !has) return;
    run.current?.abort();
    const ctl = new AbortController();
    run.current = ctl;
    setHits([]);
    setFailed([]);
    setErr("");
    setNoSites(false);
    setHidden(0);
    setProg({ done: 0, total: 1 });
    try {
      await searchStream(q.trim(), ctl.signal, (e) => {
        if (ctl.signal.aborted) return;
        if (e.total !== undefined) {
          setProg({ done: 0, total: e.total });
          setNoSites(e.total === 0);
        }
        if (e.site !== undefined) {
          setProg((p) => p && { ...p, done: p.done + 1 });
          if (e.hidden) setHidden((n) => n + e.hidden!);
          if (e.failed) setFailed((f) => [...f, e.site!]);
          else if (e.hits?.length)
            setHits((h) =>
              samePicture(
                [...(h ?? []), ...e.hits!].sort((x, y) => y.seeds - x.seeds),
              ),
            );
        }
        if (e.end) setProg((p) => p && { ...p, done: p.total });
      });
    } catch (e) {
      if (!ctl.signal.aborted) setErr((e as Error).message);
    } finally {
      if (run.current === ctl) setProg((p) => p && { ...p, done: p.total });
    }
  };
  return (
    <div className="relative">
      {busy && (
        <div
          aria-hidden="true"
          className="absolute inset-x-0 -top-px h-0.5 overflow-hidden"
        >
          <div
            className="h-full bg-accent transition-[width] duration-300 ease-out"
            style={{
              width: `${Math.max(4, (prog!.done / Math.max(1, prog!.total)) * 100)}%`,
            }}
          />
        </div>
      )}
      {(busy || failed.length > 0 || hidden > 0) && hits !== null && (
        <div className="flex items-center gap-2 border-b border-edge px-5 py-2.5 text-xs text-sub">
          {busy && <Spinner size={12} />}
          <span>
            {busy
              ? t`Searching ${prog!.done}/${prog!.total} sites · ${hits.length} found`
              : t`${hits.length} found`}
          </span>
          {hidden > 0 && (
            <span className="text-mute">
              · {t`${hidden} filtered`}
            </span>
          )}
          {failed.length > 0 && (
            <span className="text-mute" title={failed.join(", ")}>
              · {t`${failed.length} didn't answer`}
            </span>
          )}
        </div>
      )}
      {!has ? (
        <EmptyState
          icon={ICON.search}
          title={t`No search sources yet`}
          desc={
            me?.admin
              ? t`Add a Torznab address, such as one from Jackett or Prowlarr, to search with it here.`
              : t`Ask an admin to add a search source.`
          }
          action={
            me?.admin && (
              <Button onClick={onSources}>{t`Add search source`}</Button>
            )
          }
        />
      ) : hits === null ? (
        <div className="py-16 text-center text-[13px] text-sub">{t`Type what you're looking for and press Enter.`}</div>
      ) : hits.length === 0 ? (
        busy ? (
          <div className="flex justify-center py-16 text-sub">
            <Spinner />
          </div>
        ) : noSites && !err ? (
          <EmptyState
            icon={ICON.search}
            title={t`No sites to search yet`}
            desc={
              me?.admin
                ? t`Turn on sites in Search settings. After setup, sites that answer from this NAS are turned on by themselves, which can take a few minutes.`
                : t`Ask an admin to turn on sites to search.`
            }
            action={me?.admin && <Button onClick={onSites}>{t`Choose sites`}</Button>}
          />
        ) : (
          <EmptyState
            icon={ICON.search}
            title={t`Nothing found`}
            desc={
              err ||
              (failed.length
                ? t`These sources didn't answer: ${failed.join(", ")}`
                : undefined)
            }
          />
        )
      ) : (
        <div role="table" className="text-sm">
          <div
            role="row"
            className={cn(HIT_COLS, "py-2.5 text-xs font-medium text-sub")}
          >
            <span>{t`Name`}</span>
            <span className="text-right">{t`Size`}</span>
            <span className="text-right">{t`Seeds / peers`}</span>
            <span className="max-lg:hidden">{t`Source`}</span>
            <span className="max-lg:hidden">{t`Published`}</span>
            <span />
          </div>
          {hits.slice(0, SHOWN).map((h) => (
            <div
              key={h.link}
              role="row"
              className={cn(
                HIT_COLS,
                "min-h-14 animate-fade-in py-2 transition-colors last:border-b-0 hover:bg-hover",
              )}
            >
              <span className="flex min-w-0 items-center gap-3">
                <Poster src={h.poster} />
                <NameTip name={h.name}>
                  {h.page ? (
                    <a
                      href={h.page}
                      target="_blank"
                      rel="noopener noreferrer"
                      referrerPolicy="no-referrer"
                      title=""
                      className="block truncate hover:underline"
                    >
                      <Highlight text={h.name} q={q} />
                    </a>
                  ) : (
                    <div title="" className="truncate">
                      <Highlight text={h.name} q={q} />
                    </div>
                  )}
                </NameTip>
              </span>
              <span className="text-right font-mono text-xs text-sub">
                {size(h.size)}
              </span>
              <span className="text-right font-mono text-xs whitespace-nowrap">
                <span className={h.seeds ? "text-ok" : "text-mute"}>
                  {h.seeds}
                </span>
                <span className="text-mute"> / </span>
                <span className="text-sub">{h.peers}</span>
              </span>
              <span className="truncate text-xs text-sub max-lg:hidden">
                {h.source}
              </span>
              <span className="text-xs text-sub max-lg:hidden">
                {day(h.when)}
              </span>
              {added.has(h.link) ? (
                <Button size="sm" icon={ICON.check} disabled>
                  {t`Added`}
                </Button>
              ) : (
                <Button
                  size="sm"
                  icon={ICON.download}
                  onClick={() => onGrab(h.link)}
                >
                  {t`Download`}
                </Button>
              )}
            </div>
          ))}
          {hits.length > SHOWN && (
            <p className="px-5 py-3 text-center text-xs text-mute">{t`Showing the ${SHOWN} with the most seeds`}</p>
          )}
        </div>
      )}
    </div>
  );
}

/** The results' columns: name, size, seeds / peers, then on wide screens source and date, then the button */
const HIT_COLS =
  "grid grid-cols-[minmax(0,1fr)_64px_72px_84px] items-center gap-x-5 border-b border-edge px-5 lg:grid-cols-[minmax(0,1fr)_72px_88px_128px_88px_84px] lg:gap-x-8";

/** A result's picture, only for results that have one; the other sites' pictures are loaded without telling them
 * where from, and a picture that doesn't load is left out */
function Poster({ src }: { src?: string }) {
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [src]);
  if (!src || broken) return null;
  return (
    <span className="h-12 w-9 shrink-0 overflow-hidden rounded bg-field">
      <img
        src={src}
        alt=""
        loading="lazy"
        decoding="async"
        referrerPolicy="no-referrer"
        onError={() => setBroken(true)}
        className="h-full w-full object-cover"
      />
    </span>
  );
}

/** A result without a picture borrows one from a result with the same name from another site */
function samePicture(hits: Hit[]): Hit[] {
  const seen = new Map<string, string>();
  for (const h of hits) if (h.poster) seen.set(h.name.toLowerCase(), h.poster);
  return hits.map((h) =>
    h.poster || !seen.has(h.name.toLowerCase())
      ? h
      : { ...h, poster: seen.get(h.name.toLowerCase()) },
  );
}

type Menu = (typeof STATES)[number] | (typeof PLANS)[number];

/** What an empty view says: each line of the menu has its own words */
const EMPTY: Record<Menu, { title: string; desc?: string }> = {
  now: {
    title: t`Nothing downloading`,
    desc: t`Add links, magnets or a torrent file to start.`,
  },
  paused: { title: t`No paused downloads` },
  done: { title: t`Nothing finished yet` },
  fail: { title: t`No failed downloads` },
  sched: {
    title: t`No scheduled downloads`,
    desc: t`Tick "Schedule download" when adding a download to have it wait here.`,
  },
  planned: { title: t`No scheduled downloads have finished` },
};

const NAV: Record<Menu, { name: string; icon: string }> = {
  now: { name: t`Downloading`, icon: ICON.download },
  paused: { name: t`Paused`, icon: ICON.pause },
  done: { name: t`Completed`, icon: ICON.check },
  fail: { name: t`Failed`, icon: ICON.alert },
  sched: { name: t`Waiting@schedule`, icon: ICON.clock },
  planned: { name: t`Completed`, icon: ICON.check },
};

/** One line of the left menu; a folder's line has a button to take it off the list */
function NavItem({
  active,
  icon,
  name,
  count,
  onClick,
}: {
  active: boolean;
  icon: string;
  name: string;
  count?: number;
  onClick: () => void;
}) {
  // when the count goes up, +1 rises beside it and fades, so a download moving between lists is seen where it lands
  const last = useRef(count);
  const [moved, setMoved] = useState<{ by: number; n: number } | null>(null);
  useEffect(() => {
    const was = last.current;
    last.current = count;
    if (was !== undefined && count !== undefined && count > was)
      setMoved((o) => ({ by: count - was, n: (o?.n ?? 0) + 1 }));
  }, [count]);
  return (
    <div
      className={cn(
        "group relative flex items-center rounded-md max-md:shrink-0",
        active
          ? "bg-on font-medium text-ink"
          : "text-side hover:bg-tint/[0.04] hover:text-ink",
      )}
    >
      <button
        type="button"
        aria-current={active || undefined}
        onClick={onClick}
        className="flex h-9 min-w-0 flex-1 items-center gap-2.5 px-3 text-left text-sm"
      >
        <Icon d={icon} size={16} stroke={1.7} className="shrink-0" />
        <span className="min-w-0 flex-1 truncate">{name}</span>
        <span className="relative flex items-center self-stretch text-xs tabular-nums text-mute">
          {!!count && count}
          {moved && (
            <span
              aria-hidden
              className="pointer-events-none absolute inset-y-0 right-full mr-1.5 flex items-center"
            >
              <span
                key={moved.n}
                className="animate-drift font-medium text-accent"
              >
                +{moved.by}
              </span>
            </span>
          )}
        </span>
      </button>
    </div>
  );
}

/** Shows the whole name in the app's own tip when the pointer rests on it. Browser tips from title don't show
 * reliably inside the NAS page, so the names inside carry an empty title to keep a second tip away */
function NameTip({ name, children }: { name: string; children: ReactNode }) {
  return (
    <div className="group/tip relative min-w-0">
      {children}
      <div
        role="tooltip"
        className="panel pointer-events-none invisible absolute top-full left-0 z-30 mt-1.5 w-max max-w-[min(36rem,70vw)] rounded-md border border-edge px-3 py-2 text-[13px] opacity-0 shadow-lg transition-opacity group-hover/tip:visible group-hover/tip:opacity-100 group-hover/tip:delay-300"
      >
        <div className="break-all text-ink">{name}</div>
      </div>
    </div>
  );
}
