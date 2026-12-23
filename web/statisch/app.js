// Loadr im Browser: Formular mit Vorschau, Warteschlange live per Server-Sent Events,
// Dateien als Raster oder Liste, Abspielen im Browser.
(function () {
  "use strict";

  function el(tag, klasse, text) {
    var e = document.createElement(tag);
    if (klasse) e.className = klasse;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }
  function $(id) { return document.getElementById(id); }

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
    s = Math.round(s);
    var m = Math.floor(s / 60), h = Math.floor(m / 60);
    if (h) return h + " h " + (m % 60) + " min";
    if (m) return m + " min " + (s % 60) + " s";
    return s + " s";
  }
  function laenge(s) {
    if (!s) return "";
    s = Math.round(s);
    var h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, x = s % 60;
    var zz = function (n) { return (n < 10 ? "0" : "") + n; };
    return (h ? h + ":" + zz(m) : m) + ":" + zz(x);
  }
  function zeit(iso) {
    if (!iso) return "";
    return new Date(iso).toLocaleString("de-DE", { dateStyle: "short", timeStyle: "short" });
  }
  function datum(jjjjmmtt) {
    if (!jjjjmmtt || jjjjmmtt.length !== 8) return "";
    return jjjjmmtt.slice(6, 8) + "." + jjjjmmtt.slice(4, 6) + "." + jjjjmmtt.slice(0, 4);
  }
  function pfadTeile(name) { return name.split("/").map(encodeURIComponent).join("/"); }
  function holenLink(name, anzeigen) { return "/holen/" + pfadTeile(name) + (anzeigen ? "?anzeigen=1" : ""); }
  function grundname(name) {
    var n = name.split("/").pop();
    var p = n.lastIndexOf(".");
    return p > 0 ? n.slice(0, p) : n;
  }
  function endung(name) {
    var p = name.lastIndexOf(".");
    return p > 0 ? name.slice(p + 1).toUpperCase() : "";
  }
  function ordnerVon(name) {
    var p = name.lastIndexOf("/");
    return p > 0 ? name.slice(0, p) : "";
  }
  var AUDIO = ["m4a", "mp3", "opus"];
  function artVon(name) {
    var e = endung(name).toLowerCase();
    if (["mp4", "webm", "mkv", "mov", "m4v"].indexOf(e) >= 0) return "video";
    if (["mp3", "m4a", "opus", "ogg", "flac", "wav", "aac"].indexOf(e) >= 0) return "audio";
    return "sonst";
  }

  function melden(fehler) { alert(fehler.message); }

  function knopf(text, klick, klasse) {
    var b = el("button", "klein" + (klasse ? " " + klasse : ""), text);
    b.type = "button";
    b.addEventListener("click", function (ev) {
      ev.stopPropagation();
      b.disabled = true;
      Promise.resolve(klick()).catch(melden).then(function () { b.disabled = false; });
    });
    return b;
  }

  // Linien-Symbole von Lucide, dieselben wie im Menü.
  var SYMBOL = {
    play: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 5a2 2 0 0 1 3.008-1.728l11.997 6.998a2 2 0 0 1 .003 3.458l-12 7A2 2 0 0 1 5 19z"/></svg>',
    musik: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 16V3a1 1 0 0 0-1.28-.96l-10 2.917a1 1 0 0 0-.72.96V19"/><circle cx="18" cy="16" r="3"/><circle cx="6" cy="19" r="3"/></svg>'
  };

  // Bild mit Ersatz: fehlt das Bild, bleibt die Fläche mit Zeichen stehen.
  function bildFlaeche(klasse, src, art, text) {
    var f = el("div", "bildflaeche " + klasse + " art-" + (art || "video"));
    var z = el("span", "bild-zeichen");
    z.innerHTML = SYMBOL[art === "audio" ? "musik" : "play"];
    f.appendChild(z);
    if (src) {
      var i = el("img");
      i.alt = "";
      i.loading = "lazy";
      i.decoding = "async";
      i.addEventListener("load", function () { f.classList.add("hat-bild"); });
      i.addEventListener("error", function () { i.remove(); });
      i.src = src;
      f.appendChild(i);
    }
    if (text) f.appendChild(el("span", "bild-marke", text));
    return f;
  }

  function leerKarte(titel, text) {
    var d = el("div", "leer");
    d.appendChild(el("strong", "", titel));
    if (text) d.appendChild(el("span", "", text));
    return d;
  }

  // ---------- Spieler ----------
  var spieler = $("spieler");
  function abspielen(name) {
    if (!spieler) return;
    var flaeche = $("spieler-flaeche");
    flaeche.replaceChildren();
    var art = artVon(name);
    if (art === "audio") flaeche.appendChild(bildFlaeche("gross", "/bild/d/" + pfadTeile(name), "audio"));
    var m = el(art === "audio" ? "audio" : "video");
    m.controls = true;
    m.autoplay = true;
    m.preload = "metadata";
    m.src = holenLink(name, true);
    flaeche.appendChild(m);
    $("spieler-titel").textContent = grundname(name);
    $("spieler-laden").href = holenLink(name);
    spieler.showModal();
  }
  if (spieler) {
    var zu = function () { spieler.close(); };
    $("spieler-zu").addEventListener("click", zu);
    spieler.addEventListener("click", function (e) { if (e.target === spieler) zu(); });
    spieler.addEventListener("close", function () { $("spieler-flaeche").replaceChildren(); });
  }

  // ---------- Warteschlange ----------
  var STATUS = {
    wartet: ["wartet", ""], laeuft: ["läuft", "info"], fertig: ["fertig", "gut"],
    fehler: ["Fehler", "schlecht"], abgebrochen: ["abgebrochen", "warn"]
  };
  var FORMAT = { mp4: "MP4", beliebig: "Video", m4a: "M4A", mp3: "MP3", opus: "Opus" };

  function offen(a) { return a.status === "wartet" || a.status === "laeuft"; }

  function optionenText(a) {
    var t = [];
    if (a.ordner) t.push("Ordner " + a.ordner);
    if (a.nurEinzeln) t.push("ohne Playlist");
    if (a.untertitel) t.push("Untertitel");
    if (a.kapitel) t.push("Kapitel");
    if (a.werbung) t.push("ohne Werbeteile");
    if (a.start || a.ende) t.push("Ausschnitt " + (a.start || "0") + " bis " + (a.ende || "Ende"));
    return t.join(", ");
  }

  function auftragKarte(a) {
    var audio = AUDIO.indexOf(a.format) >= 0;
    var k = el("div", "beitrag auftrag status-" + a.status);
    k.appendChild(bildFlaeche("klein-bild", a.bildquelle ? "/bild/a/" + a.id : "", audio ? "audio" : "video", laenge(a.dauer)));

    var mitte = el("div", "auftrag-mitte");
    var kopf = el("div", "auftrag-kopf");
    var links = el("div", "auftrag-text");
    links.appendChild(el("div", "titel", a.titel || a.url));
    var adr = el("a", "adresse", a.url);
    adr.href = a.url;
    adr.target = "_blank";
    adr.rel = "noopener noreferrer";
    links.appendChild(adr);
    kopf.appendChild(links);

    var kn = el("div", "knoepfe");
    if (offen(a)) {
      kn.appendChild(knopf("Abbrechen", function () { return api("POST", "/api/auftraege/" + a.id + "/abbrechen"); }));
    } else {
      if (a.status === "fertig" && a.dateien && a.dateien.length === 1 && artVon(a.dateien[0]) !== "sonst") {
        kn.appendChild(knopf("Abspielen", function () { abspielen(a.dateien[0]); }, "primaer"));
      }
      if (a.status !== "fertig") kn.appendChild(knopf("Nochmal", function () { return api("POST", "/api/auftraege/" + a.id + "/wiederholen"); }));
      kn.appendChild(knopf("Entfernen", function () { return api("DELETE", "/api/auftraege/" + a.id); }));
    }
    kopf.appendChild(kn);
    mitte.appendChild(kopf);

    var z = el("div", "zeile2");
    var st = STATUS[a.status] || [a.status, ""];
    z.appendChild(el("span", "pille " + st[1], st[0]));
    z.appendChild(el("span", "", (FORMAT[a.format] || a.format) + (audio ? "" : ", " + (a.qualitaet === "beste" ? "beste Qualität" : "bis " + a.qualitaet + "p"))));
    if (a.status === "laeuft") {
      var teile = [Math.floor(a.prozent || 0) + " %"];
      if (a.anzahl > 1) teile.push("Teil " + a.nummer + " von " + a.anzahl);
      if (a.schritt === "nachbearbeiten") teile.push("wird nachbearbeitet");
      else if (a.schritt === "startet") teile.push("startet");
      if (a.groesse) teile.push(groesse(a.groesse));
      if (a.tempo) teile.push(groesse(a.tempo) + "/s");
      if (a.rest) teile.push("noch " + dauer(a.rest));
      z.appendChild(el("span", "", teile.join(" · ")));
    } else if (a.beendet) {
      z.appendChild(el("span", "", zeit(a.beendet)));
    } else {
      z.appendChild(el("span", "", "eingestellt " + zeit(a.angelegt)));
    }
    var opt = optionenText(a);
    if (opt) z.appendChild(el("span", "", opt));
    if (a.von) z.appendChild(el("span", "", "von " + a.von));
    mitte.appendChild(z);

    if (a.status === "laeuft") {
      var b = el("div", "balken" + (a.schritt === "nachbearbeiten" || a.schritt === "startet" ? " pulsiert" : "")), f = el("div");
      f.style.width = Math.min(100, a.prozent || 0) + "%";
      b.appendChild(f);
      mitte.appendChild(b);
    }
    if (a.fehler) mitte.appendChild(el("div", "fehlertext", a.fehler));
    if (a.dateien && a.dateien.length) {
      var l = el("div", "dateiliste");
      var zeigenBis = a.dateien.length > 6 ? 5 : 6;
      a.dateien.slice(0, zeigenBis).forEach(function (d) {
        var zeile = el("div", "dateizeile");
        var x = el("a", "", d);
        x.href = holenLink(d);
        zeile.appendChild(x);
        if (artVon(d) !== "sonst") {
          var p = el("button", "link-knopf", "abspielen");
          p.type = "button";
          p.addEventListener("click", function () { abspielen(d); });
          zeile.appendChild(p);
        }
        l.appendChild(zeile);
      });
      if (a.dateien.length > 6) {
        var mehr = el("a", "muted", "und " + (a.dateien.length - 5) + " weitere unter Dateien");
        mehr.href = "/dateien";
        l.appendChild(mehr);
      }
      mitte.appendChild(l);
    }
    k.appendChild(mitte);
    return k;
  }

  // Karten werden nur neu gebaut, wenn sich am Auftrag etwas geändert hat; sonst flackern die Bilder.
  var kartenStand = {};
  function zeigen(ziel, liste, leer) {
    var c = $(ziel);
    if (!c) return;
    if (!liste.length) {
      c.replaceChildren(leerKarte(leer[0], leer[1]));
      return;
    }
    var neu = liste.map(function (a) {
      var schluessel = JSON.stringify(a);
      var alt = kartenStand[a.id];
      if (alt && alt.schluessel === schluessel) return alt.karte;
      var karte = auftragKarte(a);
      kartenStand[a.id] = { schluessel: schluessel, karte: karte };
      return karte;
    });
    c.replaceChildren.apply(c, neu);
  }

  var letzteListe = [];
  function schlangeZeigen(liste) {
    letzteListe = liste;
    var laufend = liste.filter(offen).reverse();
    var q = ($("erledigt-suche") ? $("erledigt-suche").value : "").toLowerCase();
    var erledigt = liste.filter(function (a) {
      if (offen(a)) return false;
      return !q || (a.titel || "").toLowerCase().indexOf(q) >= 0 || a.url.toLowerCase().indexOf(q) >= 0;
    });
    zeigen("laufend", laufend, ["Nichts in der Warteschlange", "Adresse oben einfügen und Herunterladen drücken."]);
    zeigen("erledigt", erledigt, q ? ["Keine Treffer", ""] : ["Noch nichts erledigt", ""]);
    var n = { laeuft: 0, wartet: 0, fertig: 0, fehler: 0 };
    liste.forEach(function (a) { if (n[a.status] !== undefined) n[a.status]++; });
    Object.keys(n).forEach(function (s) {
      var z = document.querySelector('[data-zahl="' + s + '"]');
      if (z) z.textContent = n[s];
    });
    var fk = document.querySelector('[data-zahl-karte="fehler"]');
    if (fk) fk.classList.toggle("schlecht", n.fehler > 0);
    if ($("alle-nochmal")) $("alle-nochmal").hidden = n.fehler === 0;
    var ids = {};
    liste.forEach(function (a) { ids[a.id] = true; });
    Object.keys(kartenStand).forEach(function (id) { if (!ids[id]) delete kartenStand[id]; });
  }

  function uebersichtLaden() {
    return api("GET", "/api/uebersicht").then(function (u) {
      var frei = document.querySelector('[data-zahl="frei"]');
      if (frei) frei.textContent = u.gesamt ? groesse(u.frei) : "?";
      var b = $("belegt");
      if (b && u.gesamt) {
        var anteil = 1 - u.frei / u.gesamt;
        b.style.width = Math.round(anteil * 100) + "%";
        b.parentNode.title = Math.round(anteil * 100) + " % belegt von " + groesse(u.gesamt);
        b.parentNode.classList.toggle("voll", anteil > 0.9);
      }
      var dl = $("ordner-liste");
      if (dl) dl.replaceChildren.apply(dl, u.ordner.map(function (o) { var x = el("option"); x.value = o; return x; }));
      return u;
    }).catch(function () { return null; });
  }

  // ---------- Seite Herunterladen ----------
  var form = $("laden-form");
  if (form) {
    var fmt = $("format"), qual = $("qualitaet"), feld = $("url"), ordner = $("ordner");
    var haken = ["nurEinzeln", "untertitel", "kapitel", "werbung"];
    var art = "video";

    var artSetzen = function (neu, formatWahl) {
      art = neu;
      document.querySelectorAll("[data-art]").forEach(function (b) {
        if (b.tagName === "BUTTON") b.setAttribute("aria-checked", b.dataset.art === art ? "true" : "false");
        if (b.tagName === "OPTION") { b.hidden = b.dataset.art !== art; b.disabled = b.dataset.art !== art; }
      });
      if (formatWahl) fmt.value = formatWahl;
      if (!fmt.selectedOptions[0] || fmt.selectedOptions[0].dataset.art !== art) fmt.value = art === "audio" ? "mp3" : "mp4";
      document.querySelectorAll("[data-nur]").forEach(function (x) { x.hidden = x.dataset.nur !== art; });
    };
    var merken = function () {
      try {
        localStorage.setItem("loadr.format", fmt.value);
        localStorage.setItem("loadr.qualitaet", qual.value);
        localStorage.setItem("loadr.ordner", ordner.value);
        haken.forEach(function (h) { localStorage.setItem("loadr." + h, $(h).checked ? "1" : ""); });
      } catch (e) {}
    };
    var gewaehlteOptionen = function () {
      return {
        nurEinzeln: $("nurEinzeln").checked, untertitel: art === "video" && $("untertitel").checked,
        kapitel: $("kapitel").checked, werbung: $("werbung").checked,
        start: $("start").value.trim(), ende: $("ende").value.trim()
      };
    };
    var zusammenfassen = function () {
      var t = optionenText(gewaehlteOptionen());
      $("mehr-zusammenfassung").textContent = t ? "(" + t + ")" : "";
    };

    document.querySelectorAll(".umschalter [data-art]").forEach(function (b) {
      b.addEventListener("click", function () { artSetzen(b.dataset.art); merken(); zusammenfassen(); });
    });
    try {
      var f0 = localStorage.getItem("loadr.format") || "mp4";
      artSetzen(AUDIO.indexOf(f0) >= 0 ? "audio" : "video", f0);
      if (localStorage.getItem("loadr.qualitaet")) qual.value = localStorage.getItem("loadr.qualitaet");
      ordner.value = localStorage.getItem("loadr.ordner") || "";
      haken.forEach(function (h) { $(h).checked = localStorage.getItem("loadr." + h) === "1"; });
    } catch (e) { artSetzen("video"); }
    [fmt, qual, ordner].forEach(function (x) { x.addEventListener("change", merken); });
    haken.forEach(function (h) { $(h).addEventListener("change", function () { merken(); zusammenfassen(); }); });
    ["start", "ende"].forEach(function (h) { $(h).addEventListener("input", zusammenfassen); });
    zusammenfassen();

    var adressen = function () {
      return feld.value.split(/\s+/).filter(function (x) { return /^https?:\/\//i.test(x); });
    };
    // Feld wächst mit der Zahl der Zeilen.
    var groesseAnpassen = function () {
      feld.style.height = "auto";
      feld.style.height = Math.min(feld.scrollHeight + 2, 240) + "px";
    };

    // ----- Vorschau -----
    var vorschau = $("vorschau"), vorschauZeit, vorschauFuer = "", vorschauNr = 0;
    var vorschauLeeren = function () { vorschauNr++; vorschau.hidden = true; vorschau.replaceChildren(); vorschauFuer = ""; };
    // Kasten mit Titel und Text; bild und knopf sind optional.
    var vorschauMelden = function (klasse, titel, text, bild, knopf) {
      var inhalt = el("div", "vorschau-inhalt"), t = el("div", "vorschau-text");
      if (bild) inhalt.appendChild(bild);
      t.appendChild(el("div", "titel", titel));
      t.appendChild(el("div", "muted klein", text));
      if (knopf) t.appendChild(knopf);
      inhalt.appendChild(t);
      vorschau.className = "vorschau " + klasse;
      vorschau.hidden = false;
      vorschau.replaceChildren(inhalt);
    };
    var vorschauZeigen = function (v, adresse) {
      vorschau.className = "vorschau";
      var p = el("div", "vorschau-inhalt");
      p.appendChild(bildFlaeche("vorschau-bild", v.bild, art, v.playlist ? v.anzahl + " Videos" : laenge(v.dauer)));
      var t = el("div", "vorschau-text");
      t.appendChild(el("div", "titel", v.titel || adresse));
      var meta = [];
      if (v.kanal) meta.push(v.kanal);
      if (v.seite) meta.push(v.seite);
      if (v.datum) meta.push(datum(v.datum));
      if (v.aufrufe) meta.push(v.aufrufe.toLocaleString("de-DE") + " Aufrufe");
      if (v.dauer && !v.playlist) meta.push(laenge(v.dauer));
      t.appendChild(el("div", "muted klein", meta.join(" · ")));
      if (v.hoehen && v.hoehen.length) {
        t.appendChild(el("div", "pille", "verfügbar bis " + v.hoehen[v.hoehen.length - 1] + "p"));
      }
      if (v.playlist) {
        t.appendChild(el("div", "klein", "Playlist mit " + v.anzahl + " Einträgen, " + ($("nurEinzeln").checked ? "geladen wird nur das eine Video" : "alle werden geladen")));
        if (v.eintraege && v.eintraege.length) {
          var ol = el("ol", "eintraege");
          v.eintraege.slice(0, 8).forEach(function (e) {
            var li = el("li");
            li.appendChild(el("span", "", e.titel || "nicht verfügbar"));
            if (e.dauer) li.appendChild(el("span", "muted", " " + laenge(e.dauer)));
            ol.appendChild(li);
          });
          if (v.anzahl > 8) ol.appendChild(el("li", "muted", "und " + (v.anzahl - 8) + " weitere"));
          t.appendChild(ol);
        }
      }
      p.appendChild(t);
      vorschau.replaceChildren(p);
    };
    var vorschauHolen = function (adresse) {
      vorschauFuer = adresse;
      var nr = ++vorschauNr;
      vorschauMelden("laedt", "Wird geprüft …", adresse, bildFlaeche("vorschau-bild", "", art));
      api("POST", "/api/vorschau", { url: adresse }).then(function (v) {
        if (nr === vorschauNr) vorschauZeigen(v, adresse);
      }).catch(function (x) {
        if (nr === vorschauNr) vorschauMelden("fehlt", "Keine Vorschau", x.message);
      });
    };
    var vorschauPruefen = function () {
      clearTimeout(vorschauZeit);
      var l = adressen();
      $("anzahl-hinweis").textContent = l.length > 1 ? l.length + " Adressen" : "";
      if (l.length !== 1) { vorschauLeeren(); return; }
      if (l[0] === vorschauFuer) return;
      vorschauZeit = setTimeout(function () { vorschauHolen(l[0]); }, 600);
    };
    var anhaengen = function (t) {
      t = (t || "").trim();
      if (!t) return;
      feld.value = feld.value.trim() ? feld.value.trim() + "\n" + t : t;
      groesseAnpassen();
      vorschauPruefen();
    };

    feld.addEventListener("input", function () { groesseAnpassen(); vorschauPruefen(); });
    feld.addEventListener("keydown", function (e) {
      if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); form.requestSubmit(); }
    });
    $("einfuegen").addEventListener("click", function () {
      if (!navigator.clipboard || !navigator.clipboard.readText) { feld.focus(); return; }
      navigator.clipboard.readText().then(anhaengen).catch(function () { feld.focus(); });
    });
    // Adresse per Ziehen und Ablegen
    form.addEventListener("dragover", function (e) { e.preventDefault(); form.classList.add("ablage"); });
    form.addEventListener("dragleave", function () { form.classList.remove("ablage"); });
    form.addEventListener("drop", function (e) {
      e.preventDefault();
      form.classList.remove("ablage");
      anhaengen(e.dataTransfer.getData("text/uri-list") || e.dataTransfer.getData("text/plain"));
    });

    form.addEventListener("submit", function (e) {
      e.preventDefault();
      var meldung = $("laden-fehler");
      meldung.hidden = true;
      merken();
      var knopfE = form.querySelector("button[type=submit]");
      knopfE.disabled = true;
      var daten = gewaehlteOptionen();
      daten.url = feld.value;
      daten.format = fmt.value;
      daten.qualitaet = art === "audio" ? "beste" : qual.value;
      daten.ordner = ordner.value.trim();
      api("POST", "/api/auftraege", daten)
        .then(function () {
          feld.value = ""; $("start").value = ""; $("ende").value = "";
          groesseAnpassen(); vorschauLeeren(); zusammenfassen();
          $("anzahl-hinweis").textContent = "";
          feld.focus();
          if (daten.ordner) uebersichtLaden();
        })
        .catch(function (x) { meldung.textContent = x.message; meldung.hidden = false; })
        .then(function () { knopfE.disabled = false; });
    });

    document.querySelectorAll("[data-aufraeumen]").forEach(function (b) {
      b.addEventListener("click", function () {
        api("POST", "/api/aufraeumen" + (b.dataset.aufraeumen === "0" ? "?alle=1" : "")).catch(melden);
      });
    });
    $("alle-nochmal").addEventListener("click", function () { api("POST", "/api/wiederholen").catch(melden); });
    $("erledigt-suche").addEventListener("input", function () { schlangeZeigen(letzteListe); });

    // Adresse aus dem Lesezeichen (?url=…)
    var mitgegeben = new URLSearchParams(location.search).get("url");
    if (mitgegeben) {
      history.replaceState(null, "", "/");
      // Eine fremde Seite könnte den Link bauen: Vorschau erst nach Klick, damit Loadr nichts ungefragt abruft.
      feld.value = mitgegeben.trim();
      groesseAnpassen();
      vorschauFuer = feld.value;
      vorschauMelden("fehlt", "Adresse aus dem Lesezeichen", feld.value, null,
        knopf("Vorschau laden", function () { vorschauHolen(feld.value.trim()); }));
    }

    uebersichtLaden();
    setInterval(uebersichtLaden, 60000);

    var quelle, vorherFertig = -1;
    var verbinden = function () {
      quelle = new EventSource("/api/ereignisse");
      quelle.addEventListener("auftraege", function (ev) {
        var l = JSON.parse(ev.data);
        schlangeZeigen(l);
        var fertig = l.filter(function (a) { return a.status === "fertig"; }).length;
        if (vorherFertig >= 0 && fertig > vorherFertig) uebersichtLaden();
        vorherFertig = fertig;
      });
      quelle.onerror = function () {
        if (quelle.readyState === EventSource.CLOSED) setTimeout(verbinden, 3000);
      };
    };
    verbinden();
  }

  // ---------- Seite Dateien ----------
  var dateienZiel = $("dateien");
  if (dateienZiel) {
    var alle = [], suche = $("dateien-suche"), artWahl = $("dateien-art"), ordnerWahl = $("dateien-ordner"), sortWahl = $("dateien-sortierung");
    var ansicht = "raster";
    try { ansicht = localStorage.getItem("loadr.ansicht") || "raster"; } catch (e) {}
    var ansichtSetzen = function (a) {
      ansicht = a;
      document.querySelectorAll("[data-ansicht]").forEach(function (b) { b.setAttribute("aria-checked", b.dataset.ansicht === a ? "true" : "false"); });
      try { localStorage.setItem("loadr.ansicht", a); } catch (e) {}
    };
    ansichtSetzen(ansicht);

    var laden;
    var loeschen = function (d) {
      if (!confirm("„" + d.name + "“ endgültig löschen?")) return;
      return api("DELETE", "/api/dateien/" + pfadTeile(d.name)).then(laden);
    };
    var gefiltert = function () {
      var q = (suche.value || "").toLowerCase(), a = artWahl.value, o = ordnerWahl.value;
      var l = alle.filter(function (d) {
        if (q && d.name.toLowerCase().indexOf(q) < 0) return false;
        if (a && d.art !== a && !(a === "sonst" && d.art === "bild")) return false;
        if (o && ordnerVon(d.name) !== o) return false;
        return true;
      });
      var s = sortWahl.value;
      l.sort(function (x, y) {
        if (s === "alt") return x.geaendert < y.geaendert ? -1 : 1;
        if (s === "name") return grundname(x.name).localeCompare(grundname(y.name), "de");
        if (s === "groesse") return y.groesse - x.groesse;
        return x.geaendert < y.geaendert ? 1 : -1;
      });
      return l;
    };
    var rasterZeigen = function (liste) {
      var r = el("div", "dateiraster");
      liste.forEach(function (d) {
        var spielbar = d.art === "video" || d.art === "audio";
        var k = el("div", "dateikarte");
        var bild = bildFlaeche("raster-bild", spielbar ? "/bild/d/" + pfadTeile(d.name) : "", d.art, endung(d.name));
        if (spielbar) {
          bild.classList.add("klickbar");
          bild.title = "Abspielen";
          bild.addEventListener("click", function () { abspielen(d.name); });
        }
        k.appendChild(bild);
        var t = el("div", "dateikarte-text");
        var titel = el("div", "titel", grundname(d.name));
        titel.title = d.name;
        t.appendChild(titel);
        var meta = [groesse(d.groesse), zeit(d.geaendert)];
        if (ordnerVon(d.name)) meta.unshift(ordnerVon(d.name));
        t.appendChild(el("div", "muted klein", meta.join(" · ")));
        var kn = el("div", "knoepfe");
        if (spielbar) kn.appendChild(knopf("Abspielen", function () { abspielen(d.name); }));
        var h = el("a", "knopf klein", "Laden");
        h.href = holenLink(d.name);
        kn.appendChild(h);
        kn.appendChild(knopf("Löschen", function () { return loeschen(d); }, "gefahr"));
        t.appendChild(kn);
        k.appendChild(t);
        r.appendChild(k);
      });
      dateienZiel.appendChild(r);
    };
    var listeZeigen = function (liste) {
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
        var w = el("td", "zahl-rechts knoepfe-zelle");
        if (d.art === "video" || d.art === "audio") w.appendChild(knopf("Abspielen", function () { abspielen(d.name); }));
        w.appendChild(knopf("Löschen", function () { return loeschen(d); }, "gefahr"));
        z.appendChild(w);
        tb.appendChild(z);
      });
      t.appendChild(tb);
      dateienZiel.appendChild(t);
    };
    var dateienZeigen = function () {
      var liste = gefiltert();
      var summe = liste.reduce(function (s, d) { return s + d.groesse; }, 0);
      $("dateien-summe").textContent = liste.length + " Dateien, " + (groesse(summe) || "0 B");
      dateienZiel.replaceChildren();
      if (!liste.length) {
        dateienZiel.appendChild(leerKarte(alle.length ? "Keine Treffer" : "Der Zielordner ist leer", alle.length ? "" : "Heruntergeladenes erscheint hier."));
        return;
      }
      if (ansicht === "raster") rasterZeigen(liste); else listeZeigen(liste);
    };
    var ordnerFuellen = function () {
      var gewaehlt = ordnerWahl.value, gesehen = {};
      alle.forEach(function (d) { var o = ordnerVon(d.name); if (o) gesehen[o] = true; });
      var erste = el("option", "", "Alle Ordner");
      erste.value = "";
      var opts = [erste];
      Object.keys(gesehen).sort().forEach(function (o) { var x = el("option", "", o); x.value = o; opts.push(x); });
      ordnerWahl.replaceChildren.apply(ordnerWahl, opts);
      ordnerWahl.value = gesehen[gewaehlt] ? gewaehlt : "";
    };
    laden = function () {
      return api("GET", "/api/dateien").then(function (l) { alle = l; ordnerFuellen(); dateienZeigen(); })
        .catch(function (x) { dateienZiel.replaceChildren(el("div", "fehler", x.message)); });
    };
    document.querySelectorAll("[data-ansicht]").forEach(function (b) {
      b.addEventListener("click", function () { ansichtSetzen(b.dataset.ansicht); dateienZeigen(); });
    });
    suche.addEventListener("input", dateienZeigen);
    [artWahl, ordnerWahl, sortWahl].forEach(function (x) { x.addEventListener("change", dateienZeigen); });
    laden();
  }

  // ---------- Seite Einstellungen ----------
  var lz = $("lesezeichen");
  if (lz) {
    lz.href = "javascript:void(window.open(" + JSON.stringify(location.origin + "/?url=") + "+encodeURIComponent(location.href)))";
    lz.addEventListener("click", function (e) { e.preventDefault(); alert("In die Lesezeichenleiste ziehen, nicht hier klicken."); });
  }
  var vers = $("ytdlp-version");
  if (vers) {
    var standZeigen = function (s) {
      vers.textContent = s.version || "unbekannt";
      $("ytdlp-geprueft").textContent = s.geprueft ? zeit(s.geprueft) : "noch nicht";
      var f = $("ytdlp-fehler");
      f.textContent = s.fehler || "";
      f.hidden = !s.fehler;
    };
    api("GET", "/api/ytdlp").then(standZeigen);
    var ak = $("ytdlp-aktualisieren");
    ak.addEventListener("click", function () {
      ak.disabled = true;
      ak.textContent = "Wird aktualisiert …";
      api("POST", "/api/ytdlp/aktualisieren").then(standZeigen)
        .catch(function (x) { var f = $("ytdlp-fehler"); f.textContent = x.message; f.hidden = false; })
        .then(function () { ak.disabled = false; ak.textContent = "Jetzt aktualisieren"; });
    });
  }
})();
