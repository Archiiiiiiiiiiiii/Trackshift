"use strict";
const $ = (s) => document.querySelector(s),
  $$ = (s) => [...document.querySelectorAll(s)];
const esc = (v) =>
  String(v ?? "").replace(
    /[<>"'&]/g,
    (c) =>
      ({ "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;", "&": "&amp;" })[
        c
      ],
  );
const base = (p) => p?.split(/[\\/]/).pop() || "–";
const ms = (v) =>
  (v > 0 ? "+" : "") +
  (v / 1000).toLocaleString("de-DE", { maximumFractionDigits: 2 }) +
  " ms";
const size = (v) =>
  v < 1048576
    ? (v / 1024).toFixed(1) + " KiB"
    : (v / 1048576).toFixed(1) + " MiB";
const duration = (j) =>
  Object.values(j.Times).reduce((a, b) => a + b, 0) / 1000;
const state = {
  queued: "Wartet",
  probing: "Metadaten",
  analyzing: "Bildvergleich",
  ready: "Wartet auf Ausgabe",
  processing: "Spuren kopieren",
  validating: "Ausgabe prüfen",
  publishing: "Veröffentlichen",
  archiving: "Archivieren",
  completed: "Fertig",
  review: "Prüfung",
  paused: "Pausiert",
  cancelled: "Abgebrochen",
  failed: "Fehler",
};
const roles = {
  A: "Videoquelle A",
  B: "Tonquelle B",
  Series: "Serienziel",
  Movies: "Filmziel",
  Archive: "Archiv",
};
const dlg = $("#dialog"),
  content = $("#content");
let movie = false,
  sources = {},
  jobs = [],
  config,
  activeBatch,
  timer,
  requestNo = 0;
function toast(message) {
  const el = $("#toast");
  (dlg.open ? dlg : document.body).append(el);
  el.textContent = message;
  el.hidden = false;
  clearTimeout(timer);
  timer = setTimeout(() => (el.hidden = true), 6500);
}
async function api(url, data) {
  const r = await fetch(
    "/api/" + url,
    data === undefined
      ? {}
      : {
          method: "POST",
          headers: { "X-TrackShift": "1", "Content-Type": "application/json" },
          body: JSON.stringify(data),
        },
  );
  if (!r.ok) throw Error(await r.text());
  return r.json();
}
window.addEventListener("unhandledrejection", (e) => {
  e.preventDefault();
  toast(e.reason.message || String(e.reason));
});
function modal(title, html) {
  $("#modalTitle").textContent = title;
  content.innerHTML = html;
  if (!dlg.open) dlg.showModal();
}
$("#close").onclick = () => dlg.close();
dlg.onclose = () => {
  content.innerHTML = "";
  document.body.append($("#toast"));
};
function tab(name) {
  $$("main section").forEach((el) => (el.hidden = el.id !== name));
  $$("[data-tab]").forEach((el) =>
    el.classList.toggle("active", el.dataset.tab === name),
  );
  if (name === "config") settings();
}
$$("[data-tab]").forEach((b) => (b.onclick = () => tab(b.dataset.tab)));
function reset() {
  sources = {};
  $$("[data-pick]").forEach((b) => {
    b.classList.remove("chosen");
    b.querySelector("small").textContent = movie
      ? "Datei oder Ordner auswählen"
      : "Ordner auswählen";
  });
  $("#intro").textContent =
    (movie
      ? "Zwei Filmdateien oder Filmordner wählen. "
      : "Zwei Ordner derselben Serie wählen. ") +
    "Mit der zweiten Bestätigung startet die Verarbeitung. Danach werden beide Originale archiviert.";
}
$$("[data-mode]").forEach(
  (b) =>
    (b.onclick = () => {
      movie = b.dataset.mode === "movie";
      $$("[data-mode]").forEach((el) =>
        el.classList.toggle("active", b === el),
      );
      reset();
    }),
);
async function browse(role, kind, commit, path = "") {
  const query = new URLSearchParams({
    role,
    path,
    settings: kind === "settings" ? "1" : "0",
  });
  const { dir, parent, entries } = await api("browse?" + query);
  const list = entries.filter(
    (x) => x.Dir || kind === "file" || kind === "movie",
  );
  modal(
    roles[role],
    `<p class="muted">${esc(dir)}</p><small>${kind === "series" ? entries.filter((x) => !x.Dir).length + " Videodatei(en) im aktuellen Ordner. Unterordner werden mit durchsucht." : ""}</small><div class="list">${parent ? '<button id="up">↑ Übergeordneter Ordner</button>' : ""}${list.map((x, i) => `<button data-index="${i}">${x.Dir ? "▸" : "◇"} &nbsp;${esc(x.Name)}</button>`).join("") || (kind === "series" ? "<p>Keine Unterordner</p>" : "<p>Keine passenden Einträge</p>")}</div><div class="actions">${kind === "file" ? "<small>Datei zur Zuordnung auswählen</small>" : '<button id="choose" class="primary">Diesen Ordner übernehmen</button>'}</div>`,
  );
  const go = (p) => browse(role, kind, commit, p);
  if (parent) $("#up").onclick = () => go(parent);
  if ($("#choose")) $("#choose").onclick = () => commit(dir);
  $$("[data-index]").forEach(
    (b) =>
      (b.onclick = () => {
        const x = list[b.dataset.index];
        if (x.Dir) return go(x.Path);
        modal(
          "Datei bestätigen",
          `<p>${esc(x.Path)}</p><div class="actions"><button id="back">Zurück</button><button class="primary" id="fileOK">Datei übernehmen</button></div>`,
        );
        $("#back").onclick = () => go(dir);
        $("#fileOK").onclick = () => commit(x.Path);
      }),
  );
}
$$("[data-pick]").forEach(
  (b) =>
    (b.onclick = () => {
      const role = b.dataset.pick;
      return browse(role, movie ? "movie" : "series", async (path) => {
        dlg.close();
        sources[role] = path;
        $("#source" + role).textContent = path;
        b.classList.add("chosen");
        if (!sources.A || !sources.B) return;
        $$("[data-pick]").forEach((x) => (x.disabled = true));
        try {
          activeBatch = await api("batch", { ...sources, Movie: movie });
          reset();
          toast("Stapel angelegt");
          await refresh();
        } catch (e) {
          reset();
          throw e;
        } finally {
          $$("[data-pick]").forEach((x) => (x.disabled = false));
        }
      });
    }),
);
function button(key, label, cls = "") {
  return `<button data-action="${key}" class="${cls}">${label}</button>`;
}
function row(j, open) {
  const r = j.Result,
    p = j.Pair,
    review = j.State === "review",
    complete = j.State === "completed";
  let buttons = "",
    extra = "";
  if (review) {
    if (!j.Published) buttons += button("pair", "Dateien zuordnen");
    if (j.Files[1].Original.Size && !j.Published)
      buttons += button("editor", "Bilder abgleichen");
    if (r.Class === "drift") {
      extra = `<p>Abweichung am Ende ${ms(r.Drift)} · Dauerfaktor ${r.Ratio.toFixed(7)}. Ton wird als FLAC neu kodiert. Artefakte und größere Dateien sind möglich.</p>`;
      buttons +=
        button("tempo", "Tempo ändern, Tonhöhe halten") +
        button("pitch", "Tempo und Tonhöhe ändern");
    }
    if (p.A && p.B) buttons += button("retry", "Erneut versuchen", "primary");
    if (!j.Published) buttons += button("cancel", "Abbrechen");
  } else if (complete && j.Published) {
    const archived = j.Files.some((f) =>
      ["archived", "restoring"].includes(f.Status),
    );
    extra = j.Files.map(
      (f, i) =>
        `<div class="file"><span>${esc(base(f.Path))} · ${size(f.Original.Size)}<small>${esc(f.Archive)} · ${{ archived: "Archiviert", restored: "Wiederhergestellt", missing: "Extern entfernt", deleted: "Gelöscht", restoring: "Wiederherstellung prüfen" }[f.Status] || "–"}</small></span>${f.Status === "archived" ? button("restore:" + i, "Wiederherstellen") + button("delete:" + i, "Löschen", "danger") : ""}</div>`,
    ).join("");
    if (archived)
      buttons +=
        button("reconcile", "Bestand prüfen") +
        button("restore", "Beide wiederherstellen") +
        button("deleteBatch", "Stapelarchiv löschen", "danger");
  } else if (j.State === "cancelled" || j.State === "failed") {
    buttons += button("retry", "Erneut versuchen");
  } else if (!complete && !["publishing", "archiving"].includes(j.State)) {
    buttons +=
      j.State === "paused"
        ? button("resume", "Fortsetzen", "primary")
        : button("pause", "Pausieren");
    buttons += button("cancel", "Abbrechen");
  }
  return `<details class="row" data-id="${j.ID}" ${open ? "open" : ""}><summary><span><strong>${esc(p.Key || "Zuordnung offen")} · ${esc(base(p.A || p.B))}</strong><small>${review ? esc(j.Reason) : new Date(j.Created).toLocaleString("de-DE") + " · " + duration(j).toFixed(1) + " s"}</small></span>${r.Points?.length ? `<span>${ms(r.Offset)}</span>` : ""}<span class="badge ${review ? "warn" : ""}">${j.Skipped ? "Bereits vorhanden" : state[j.State]}</span></summary>
 <p>A &nbsp; ${esc(p.A || p.OptionsA?.join(" · ") || "fehlt")}</p><p>B &nbsp; ${esc(p.B || p.OptionsB?.join(" · ") || "fehlt")}</p>
 ${j.Target ? `<p>Ziel &nbsp; ${esc(j.Target)}</p>` : ""}
 ${j.Warning ? `<p class="badge warn">${esc(j.Warning)}</p>` : ""}
 ${r.Reason ? `<p>${esc(r.Reason)}</p>` : ""}
 ${r.Points?.length ? `<p class="muted">${r.Points.length} Messpunkte · größte Abweichung ${ms(r.Residual)} · geschätzte Zeitauflösung ±${(r.Precision / 1000).toFixed(1)} ms</p>` : ""}
 ${extra}<div class="actions">${buttons}${button("details", "Technische Details")}</div></details>`;
}
const empty = (title, text) =>
  `<div class="empty"><strong>${title}</strong>${text}</div>`;
async function refresh() {
  const n = ++requestNo;
  const data = await api("jobs");
  if (n !== requestNo) return;
  jobs = data;
  const open = $$("details[open]").map((d) => d.dataset.id);
  const render = (list) =>
    list.map((j) => row(j, open.includes(j.ID))).join("");
  const done = jobs.filter((j) =>
    ["completed", "failed", "cancelled"].includes(j.State),
  );
  const issues = jobs.filter((j) => j.State === "review");
  const pending = jobs
    .filter((j) => !done.includes(j) && !issues.includes(j))
    .reverse();
  $("#count").textContent = issues.length;
  $("#usage").textContent =
    size(
      done.reduce(
        (sum, j) =>
          sum +
          j.Files.filter((f) => f.Status === "archived").reduce(
            (n, f) => n + f.Stored.Size,
            0,
          ),
        0,
      ),
    ) + " im Archiv";
  $("#queue").innerHTML =
    render(pending) ||
    empty(
      "Keine laufenden Aufträge",
      "Abgeschlossene Aufträge findest du im Verlauf.",
    );
  $("#issues").innerHTML =
    render(issues) || empty("Keine offenen Prüfungen", "");
  $("#done").innerHTML = render(done) || empty("Noch keine Einträge", "");
  const batch = jobs.filter(
    (j) => j.Batch === (pending[0]?.Batch || activeBatch || jobs[0]?.Batch),
  );
  const finished = batch.filter((j) => done.includes(j) || issues.includes(j));
  const completed = finished.filter(
    (j) => j.State === "completed" && !j.Skipped,
  );
  const eta =
    completed.length >= 3 && pending.length
      ? Math.round(
          (completed.reduce((s, j) => s + duration(j), 0) / completed.length) *
            (batch.length - finished.length),
        )
      : 0;
  $("#summary").textContent = batch.length
    ? `${finished.length} von ${batch.length} bearbeitet · ${batch.length - finished.length} offen${eta ? " · ca. " + eta + " s" : ""}`
    : "";
  $("#progress").innerHTML = batch.length
    ? `<progress max="${batch.length}" value="${finished.length}"></progress>`
    : "";
}
async function act(j, Action, more = {}) {
  await api("action", { ID: j.ID, Action, Index: -1, ...more });
  if (dlg.open) dlg.close();
  await refresh();
}
function pair(j, a = j.Pair.A, b = j.Pair.B) {
  modal(
    "Manuelle Zuordnung",
    `<p>Die gewählten Dateien werden erneut geprüft. A liefert immer das Video.</p>${["A", "B"].map((role, i) => `<div class="file"><span>${role} · ${esc([a, b][i] || "fehlt")}</span><button id="pick${role}">Datei wählen</button></div>`).join("")}<div class="actions"><button id="confirmPair" class="primary" ${a && b ? "" : "disabled"}>Zuordnung bestätigen</button></div>`,
  );
  $("#pickA").onclick = () => browse("A", "file", (p) => pair(j, p, b));
  $("#pickB").onclick = () => browse("B", "file", (p) => pair(j, a, p));
  $("#confirmPair").onclick = () => act(j, "pair", { A: a, B: b });
}
async function editor(j) {
  let marks = [],
    pos = { A: j.Result.Points?.[0]?.A || 0, B: j.Result.Points?.[0]?.B || 0 },
    busy = false;
  modal(
    "Bilder abgleichen",
    `<p class="muted">Position in Sekunden ab Videostart. PTS zeigt den ursprünglichen Zeitstempel.</p><div class="grid editor">${["A", "B"].map((k) => `<div><strong>${roles[k]}</strong><img alt="Bild ${k}" id="image${k}"><small id="pts${k}"></small><input type="number" step="0.001" min="0" aria-label="Sekunden ${k}" id="time${k}"><div class="actions"><button data-frame="${k}-1">−1</button><button data-frame="${k}1">+1</button><button data-frame="${k}0">Springen</button></div></div>`).join("")}</div>
 <div class="actions"><button id="near">Ähnliches Bild in B suchen</button><button id="mark">Bildpaar markieren</button></div><ol id="marks"></ol><p id="offset"></p><div class="actions"><button id="apply" class="primary" disabled>Versatz prüfen und anwenden</button></div>`,
  );
  async function frame(k, Dir = 0, Find = false) {
    if (busy) return;
    busy = true;
    try {
      const x = await api("frame", { ID: j.ID, Role: k, ...pos, Dir, Find });
      if (!$("#image" + k)) return;
      pos[k] = x.time;
      $("#image" + k).src = x.image;
      $("#time" + k).value = x.time / 1e6;
      $("#pts" + k).textContent = "PTS " + (x.pts / 1e6).toFixed(6) + " s";
      $("#offset").textContent = "Aktueller Versatz " + ms(pos.A - pos.B);
    } finally {
      busy = false;
    }
  }
  function showMarks() {
    $("#marks").innerHTML = marks
      .map(
        (m, i) =>
          `<li>${m.A / 1e6} s ↔ ${m.B / 1e6} s · ${ms(m.A - m.B)} <button data-remove="${i}">×</button></li>`,
      )
      .join("");
    $("#apply").disabled = !marks.length;
    $$("[data-remove]").forEach(
      (b) =>
        (b.onclick = () => {
          marks.splice(+b.dataset.remove, 1);
          showMarks();
        }),
    );
  }
  $$("[data-frame]").forEach(
    (b) =>
      (b.onclick = async () => {
        if (busy) return;
        const k = b.dataset.frame[0],
          dir = +b.dataset.frame.slice(1),
          old = pos[k];
        if (!dir) pos[k] = Math.round(+$("#time" + k).value * 1e6);
        try {
          await frame(k, dir);
        } catch (e) {
          pos[k] = old;
          throw e;
        }
      }),
  );
  $("#near").onclick = () => frame("B", 0, true);
  $("#mark").onclick = () => {
    if (!busy && $("#imageA").src && $("#imageB").src) {
      marks.push({ ...pos });
      showMarks();
    }
  };
  $("#apply").onclick = () => act(j, "marks", { Marks: marks });
  await frame("A");
  if (dlg.open) await frame("B");
}
$("main").addEventListener("click", async (e) => {
  const b = e.target.closest("[data-action]");
  if (!b) return;
  const j = jobs.find((j) => j.ID === b.closest("details").dataset.id),
    [action, i] = b.dataset.action.split(":");
  if (action === "details")
    return modal(
      "Technische Details",
      `<pre>${esc(JSON.stringify(await api("details?id=" + j.ID), null, 2))}</pre>`,
    );
  if (action === "pair") return pair(j);
  if (action === "editor") return editor(j);
  const opts = { Index: i === undefined ? -1 : +i };
  if (action.startsWith("delete")) {
    const batch = action === "deleteBatch";
    const files = (
      batch ? jobs.filter((x) => x.Batch === j.Batch) : [j]
    ).flatMap((x) =>
      x.Files.filter((f, k) => f.Status === "archived" && (batch || k === +i)),
    );
    if (
      !confirm(
        `${files.length} archivierte Originale dauerhaft löschen?\n${files.map((f) => f.Archive).join("\n")}\nDie Ausgabe bleibt erhalten.`,
      )
    )
      return;
    opts.Confirm = batch ? j.Batch : j.ID;
  }
  if (["tempo", "pitch"].includes(action)) {
    if (
      !confirm(
        "Ton als FLAC neu kodieren und " +
          (action === "tempo" ? "Tonhöhe beibehalten" : "Tonhöhe mitändern") +
          "? Artefakte möglich.",
      )
    )
      return;
    opts.Confirm = j.ID;
  }
  b.disabled = true;
  try {
    await act(j, action, opts);
  } finally {
    b.disabled = false;
  }
});
async function settings() {
  config = await api("config");
  renderSettings();
}
function renderSettings() {
  const form = $("#settings"),
    fields = [
      ["Threads", "Threads je Decoder", 1, 16],
      ["Workers", "Parallele Analysen", 1, 3],
      ["Windows", "Max. Fenster", 6, 150],
      ["Range", "Suchradius (s)", 1, 50],
      ["Seconds", "Zeitlimit (s)", 5, 3600],
    ];
  form.innerHTML = `<div class="panel"><h3>Serververzeichnisse</h3>${Object.entries(
    roles,
  )
    .map(
      ([k, v]) =>
        `<div class="file"><span>${v}<small>${esc(config[k])}</small></span><button type="button" data-root="${k}">Ändern</button></div>`,
    )
    .join("")}</div>
 <div class="panel"><h3>Verarbeitung</h3><div class="grid">${fields.map(([k, label, min, max]) => `<label>${label}<input required type="number" min="${min}" max="${max}" name="${k}" value="${config[k] ?? config.Limits[k]}"></label>`).join("")}</div>
 <label class="inline"><input type="checkbox" name="Overlap" ${config.Overlap ? "checked" : ""}>Während der Ausgabe die nächste Folge analysieren</label>
 <div class="actions"><button class="primary">Einstellungen speichern</button><button type="button" id="reset">Lernhistorie zurücksetzen</button></div></div>`;
  form.oninput = () => {
    fields.forEach(([k]) => {
      (k in config ? config : config.Limits)[k] = +form.elements[k].value;
    });
    config.Overlap = form.elements.Overlap.checked;
  };
  $$("[data-root]").forEach(
    (b) =>
      (b.onclick = () =>
        browse(b.dataset.root, "settings", (p) => {
          config[b.dataset.root] = p;
          dlg.close();
          renderSettings();
        })),
  );
  form.onsubmit = async (e) => {
    e.preventDefault();
    form.oninput();
    await api("config", config);
    reset();
    toast("Einstellungen gespeichert");
  };
  $("#reset").onclick = async () => {
    if (confirm("Alle gelernten Versätze und Fehlversuche zurücksetzen?")) {
      await api("action", { Action: "reset", Confirm: "RESET" });
      toast("Lernhistorie geleert");
    }
  };
}
reset();
tab("start");
refresh();
const events = new EventSource("/api/events");
events.onmessage = () => {
  $("#online").textContent = "Verbunden";
  $("#online").className = "live";
  refresh();
};
events.onerror = () => {
  $("#online").textContent = "Verbindung unterbrochen";
  $("#online").className = "";
};
