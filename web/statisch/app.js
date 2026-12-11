// Loadr im Browser: Formular, Warteschlange live per Server-Sent Events, Dateiliste.
(function () {
  "use strict";

  function el(tag, klasse, text) {
    var e = document.createElement(tag);
    if (klasse) e.className = klasse;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }

  function api(methode, pfad, daten) {
    var o = { method: methode, headers: { "X-Loadr": "1" } };
    if (daten !== undefined) {
      o.headers["Content-Type"] = "application/json";
      o.body = JSON.stringify(daten);
    }
    return fetch(pfad, o).then(function (r) {
      if (r.status === 401) { location.href = "/sso/seite?ziel=" + encodeURIComponent(location.pathname); throw new Error("Bitte anmelden"); }
      if (r.status === 204) return null;
      return r.json().then(function (j) {
        if (!r.ok) throw new Error(j && j.fehler ? j.fehler : "Fehler " + r.status);
        return j;
      });
    });
  }

  function groesse(b) {
    if (!b) return "";
    var e = ["B", "KB", "MB", "GB", "TB"], i = 0;
    while (b >= 1024 && i < e.length - 1) { b /= 1024; i++; }
    return b.toLocaleString("de-DE", { maximumFractionDigits: i > 1 ? 1 : 0 }) + " " + e[i];
  }
  function dauer(s) {
    if (!s) return "";
    var m = Math.floor(s / 60), h = Math.floor(m / 60);
    if (h) return h + " h " + (m % 60) + " min";
    if (m) return m + " min " + (s % 60) + " s";
    return s + " s";
  }
  function zeit(iso) {
    if (!iso) return "";
    return new Date(iso).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" });
  }
  function holenLink(name) {
    return "/holen/" + name.split("/").map(encodeURIComponent).join("/");
  }

  var STATUS = {
    wartet: ["wartet", ""], laeuft: ["läuft", "info"], fertig: ["fertig", "gut"],
    fehler: ["Fehler", "schlecht"], abgebrochen: ["abgebrochen", "warn"]
  };
  var FORMAT = { mp4: "MP4", beliebig: "Video", m4a: "M4A", mp3: "MP3", opus: "Opus" };

  function knopf(text, klick, klasse) {
    var b = el("button", "klein" + (klasse ? " " + klasse : ""), text);
    b.type = "button";
    b.addEventListener("click", function () {
      b.disabled = true;
      Promise.resolve(klick()).catch(function (e) { alert(e.message); }).then(function () { b.disabled = false; });
    });
    return b;
  }

  function auftragKarte(a) {
    var k = el("div", "beitrag auftrag");
    var links = el("div");
    links.appendChild(el("div", "titel", a.titel || a.url));
    if (a.titel) links.appendChild(el("div", "adresse", a.url));
    k.appendChild(links);

    var kn = el("div", "knoepfe");
    if (a.status === "wartet" || a.status === "laeuft") {
      kn.appendChild(knopf("Abbrechen", function () { return api("POST", "/api/auftraege/" + a.id + "/abbrechen"); }));
    } else {
      if (a.status !== "fertig") kn.appendChild(knopf("Nochmal", function () { return api("POST", "/api/auftraege/" + a.id + "/wiederholen"); }));
      kn.appendChild(knopf("Entfernen", function () { return api("DELETE", "/api/auftraege/" + a.id); }));
    }
    k.appendChild(kn);

    var z = el("div", "zeile2");
    var st = STATUS[a.status] || [a.status, ""];
    z.appendChild(el("span", "pille " + st[1], st[0]));
    z.appendChild(el("span", "", (FORMAT[a.format] || a.format) + (a.format === "mp4" || a.format === "beliebig" ? ", " + (a.qualitaet === "beste" ? "beste Qualität" : "bis " + a.qualitaet + "p") : "")));
    if (a.status === "laeuft") {
      var teile = [Math.floor(a.prozent || 0) + " %"];
      if (a.anzahl > 1) teile.push("Teil " + a.nummer + " von " + a.anzahl);
      if (a.schritt === "nachbearbeiten") teile.push("wird nachbearbeitet");
      if (a.groesse) teile.push(groesse(a.groesse));
      if (a.tempo) teile.push(groesse(a.tempo) + "/s");
      if (a.rest) teile.push("noch " + dauer(a.rest));
      z.appendChild(el("span", "", teile.join(" · ")));
    } else if (a.beendet) {
      z.appendChild(el("span", "", zeit(a.beendet)));
    } else {
      z.appendChild(el("span", "", "eingestellt " + zeit(a.angelegt)));
    }
    if (a.von) z.appendChild(el("span", "", "von " + a.von));
    k.appendChild(z);

    if (a.status === "laeuft") {
      var b = el("div", "balken"), f = el("div");
      f.style.width = Math.min(100, a.prozent || 0) + "%";
      b.appendChild(f);
      k.appendChild(b);
    }
    if (a.fehler) k.appendChild(el("div", "fehlertext", a.fehler));
    if (a.dateien && a.dateien.length) {
      var l = el("div", "dateiliste");
      a.dateien.forEach(function (d) {
        var x = el("a", "", d);
        x.href = holenLink(d);
        l.appendChild(x);
      });
      k.appendChild(l);
    }
    return k;
  }

  function zeigen(ziel, liste, leerText) {
    var c = document.getElementById(ziel);
    if (!c) return;
    c.replaceChildren();
    if (!liste.length) { c.appendChild(el("div", "leer", leerText)); return; }
    liste.forEach(function (a) { c.appendChild(auftragKarte(a)); });
  }

  function schlangeZeigen(liste) {
    var laufend = liste.filter(function (a) { return a.status === "laeuft" || a.status === "wartet"; }).reverse();
    var erledigt = liste.filter(function (a) { return a.status !== "laeuft" && a.status !== "wartet"; });
    zeigen("laufend", laufend, "Nichts in der Warteschlange.");
    zeigen("erledigt", erledigt, "Noch nichts erledigt.");
  }

  // ---------- Seite Herunterladen ----------
  var form = document.getElementById("laden-form");
  if (form) {
    var fmt = document.getElementById("format"), qual = document.getElementById("qualitaet");
    try {
      if (localStorage.getItem("loadr.format")) fmt.value = localStorage.getItem("loadr.format");
      if (localStorage.getItem("loadr.qualitaet")) qual.value = localStorage.getItem("loadr.qualitaet");
    } catch (e) {}
    function audio() { qual.disabled = ["m4a", "mp3", "opus"].indexOf(fmt.value) >= 0; }
    fmt.addEventListener("change", audio);
    audio();

    var feld = document.getElementById("url");
    feld.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); form.requestSubmit(); }
    });
    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var meldung = document.getElementById("laden-fehler");
      meldung.hidden = true;
      try { localStorage.setItem("loadr.format", fmt.value); localStorage.setItem("loadr.qualitaet", qual.value); } catch (x) {}
      var knopfE = form.querySelector("button[type=submit]");
      knopfE.disabled = true;
      api("POST", "/api/auftraege", { url: feld.value, format: fmt.value, qualitaet: qual.value })
        .then(function () { feld.value = ""; feld.focus(); })
        .catch(function (x) { meldung.textContent = x.message; meldung.hidden = false; })
        .then(function () { knopfE.disabled = false; });
    });

    document.querySelectorAll("[data-aufraeumen]").forEach(function (b) {
      b.addEventListener("click", function () {
        api("POST", "/api/aufraeumen" + (b.dataset.aufraeumen === "0" ? "?alle=1" : "")).catch(function (x) { alert(x.message); });
      });
    });

    var quelle;
    function verbinden() {
      quelle = new EventSource("/api/ereignisse");
      quelle.addEventListener("auftraege", function (ev) { schlangeZeigen(JSON.parse(ev.data)); });
      quelle.onerror = function () {
        if (quelle.readyState === EventSource.CLOSED) setTimeout(verbinden, 3000);
      };
    }
    verbinden();
  }

  // ---------- Seite Dateien ----------
  var dateienZiel = document.getElementById("dateien");
  if (dateienZiel) {
    var alle = [], suche = document.getElementById("dateien-suche");
    function dateienZeigen() {
      var q = (suche.value || "").toLowerCase();
      var liste = alle.filter(function (d) { return !q || d.name.toLowerCase().indexOf(q) >= 0; });
      var summe = liste.reduce(function (s, d) { return s + d.groesse; }, 0);
      document.getElementById("dateien-summe").textContent = liste.length + " Dateien, " + (groesse(summe) || "0 B");
      dateienZiel.replaceChildren();
      if (!liste.length) { dateienZiel.appendChild(el("div", "leer", alle.length ? "Keine Treffer." : "Der Zielordner ist leer.")); return; }
      var t = el("table"), kopf = el("tr");
      ["Name", "Größe", "Geändert", ""].forEach(function (h, i) { kopf.appendChild(el("th", i === 2 ? "weg" : "", h)); });
      var thead = el("thead"); thead.appendChild(kopf); t.appendChild(thead);
      var tb = el("tbody");
      liste.forEach(function (d) {
        var z = el("tr", "zeile");
        var n = el("td", "name"), a = el("a", "", d.name);
        a.href = holenLink(d.name);
        n.appendChild(a);
        z.appendChild(n);
        z.appendChild(el("td", "zahl-rechts", groesse(d.groesse)));
        z.appendChild(el("td", "weg muted", zeit(d.geaendert)));
        var w = el("td", "zahl-rechts");
        w.appendChild(knopf("Löschen", function () {
          if (!confirm("„" + d.name + "“ endgültig löschen?")) return;
          return api("DELETE", "/api/dateien/" + d.name.split("/").map(encodeURIComponent).join("/")).then(laden);
        }, "gefahr"));
        z.appendChild(w);
        tb.appendChild(z);
      });
      t.appendChild(tb);
      dateienZiel.appendChild(t);
    }
    function laden() {
      return api("GET", "/api/dateien").then(function (l) { alle = l; dateienZeigen(); })
        .catch(function (x) { dateienZiel.replaceChildren(el("div", "fehler", x.message)); });
    }
    suche.addEventListener("input", dateienZeigen);
    laden();
  }

  // ---------- Seite Einstellungen ----------
  var vers = document.getElementById("ytdlp-version");
  if (vers) {
    function standZeigen(s) {
      vers.textContent = s.version || "unbekannt";
      document.getElementById("ytdlp-geprueft").textContent = s.geprueft ? zeit(s.geprueft) : "noch nicht";
      var f = document.getElementById("ytdlp-fehler");
      f.textContent = s.fehler || "";
      f.hidden = !s.fehler;
    }
    api("GET", "/api/ytdlp").then(standZeigen);
    var ak = document.getElementById("ytdlp-aktualisieren");
    ak.addEventListener("click", function () {
      ak.disabled = true;
      ak.textContent = "Wird aktualisiert …";
      api("POST", "/api/ytdlp/aktualisieren").then(standZeigen)
        .catch(function (x) { var f = document.getElementById("ytdlp-fehler"); f.textContent = x.message; f.hidden = false; })
        .then(function () { ak.disabled = false; ak.textContent = "Jetzt aktualisieren"; });
    });
  }
})();
