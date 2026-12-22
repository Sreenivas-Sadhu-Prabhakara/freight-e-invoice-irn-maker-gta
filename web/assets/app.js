/* Freight e-invoice IRN maker — the interface. All arithmetic happens in the
   Go binary; this file only moves form values to and from /api. Money travels
   as integer paise and rates as thousandths of a per cent, so no float ever
   touches an amount. */
(function () {
  "use strict";

  var $ = function (s, r) { return (r || document).querySelector(s); };
  var $$ = function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); };
  var state = null;       // last /api/state
  var current = null;     // invoice being edited (as saved), or null for new
  var lineSeq = 0;

  // ---------- money and rates without floats ----------
  function toPaise(raw) {
    var s = String(raw || "").replace(/[₹,\s]/g, "").replace(/^Rs\.?/i, "");
    if (s === "") return 0;
    if (!/^\d*(\.\d{0,2})?$/.test(s)) throw new Error("“" + raw + "” is not an amount in rupees and paise");
    var parts = s.split(".");
    var frac = ((parts[1] || "") + "00").slice(0, 2);
    return parseInt(parts[0] || "0", 10) * 100 + parseInt(frac, 10);
  }
  function rupees(p) {
    p = Number(p) || 0;
    var neg = p < 0; if (neg) p = -p;
    var whole = String(Math.floor(p / 100)), frac = String(p % 100).padStart(2, "0");
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), out = [];
      while (head.length > 2) { out.unshift(head.slice(-2)); head = head.slice(0, -2); }
      out.unshift(head); whole = out.join(",") + "," + tail;
    }
    return (neg ? "-" : "") + whole + "." + frac;
  }
  function plain(p) { p = Number(p) || 0; return Math.floor(p / 100) + "." + String(p % 100).padStart(2, "0"); }
  function toRate(raw) {
    var s = String(raw || "").replace(/[%\s]/g, "");
    if (s === "") return 0;
    if (!/^\d+(\.\d{1,3})?$/.test(s)) throw new Error("“" + raw + "” is not a rate");
    var parts = s.split(".");
    return parseInt(parts[0], 10) * 1000 + parseInt(((parts[1] || "") + "000").slice(0, 3), 10);
  }
  function rateText(r) { r = Number(r) || 0; var s = Math.floor(r / 1000) + "." + String(r % 1000).padStart(3, "0"); return s.replace(/\.?0+$/, ""); }

  // ---------- plumbing ----------
  function api(method, path, body) {
    var opt = { method: method, headers: {} };
    if (body !== undefined) { opt.headers["Content-Type"] = "application/json"; opt.body = JSON.stringify(body); }
    return fetch(path, opt).then(function (res) {
      return res.json().catch(function () { return {}; }).then(function (data) {
        if (!res.ok) { var e = new Error(data.error || ("HTTP " + res.status)); e.data = data; throw e; }
        return data;
      });
    });
  }
  var flashTimer = null;
  function flash(msg, level) {
    var f = $("#flash");
    f.textContent = msg; f.dataset.level = level || ""; f.hidden = false;
    clearTimeout(flashTimer);
    flashTimer = setTimeout(function () { f.hidden = true; }, level === "bad" ? 9000 : 4000);
  }
  function el(tag, attrs, kids) {
    var n = document.createElement(tag);
    Object.keys(attrs || {}).forEach(function (k) {
      if (k === "text") n.textContent = attrs[k];
      else if (k === "class") n.className = attrs[k];
      else n.setAttribute(k, attrs[k]);
    });
    (kids || []).forEach(function (c) { if (c) n.appendChild(typeof c === "string" ? document.createTextNode(c) : c); });
    return n;
  }
  function option(value, label, selected) { var o = el("option", { value: value, text: label }); if (selected) o.selected = true; return o; }

  // ---------- tabs ----------
  function show(tab) {
    $$("[data-tab]").forEach(function (b) { b.setAttribute("aria-pressed", String(b.dataset.tab === tab)); });
    ["list", "edit", "settings"].forEach(function (t) { $("#panel-" + t).hidden = t !== tab; });
  }
  $$("[data-tab]").forEach(function (b) { b.addEventListener("click", function () { show(b.dataset.tab); }); });

  // ---------- state ----------
  var statusLabel = { draft: ["Draft — fix errors", "bad"], ready: ["Ready for IRP", "warn"], irn: ["IRN attached", "ok"], cancelled: ["IRN cancelled", "bad"], "no-irn": ["No IRN needed", ""] };

  function load() {
    return api("GET", "/api/state").then(function (s) {
      state = s;
      $("#data-file").textContent = s.dataFile;
      renderList(); fillSettings(); fillStates(); renderLawNote();
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  // Saved figures that are out of date, each with one button to take the new
  // one, and how many saved invoices were taxed by a rule that had ended.
  function renderLawNote() {
    var box = $("#law-note"); box.textContent = "";
    state.outdated.forEach(function (o) {
      var b = el("button", { class: "btn primary", type: "button", text: "Use " + rateText(o.current) + "% from now on" });
      b.addEventListener("click", function () {
        var p = Object.assign({}, state.params); p[o.param] = o.current;
        b.disabled = true;
        api("PUT", "/api/params", p).then(function (s) {
          state = s; fillSettings(); renderList(); renderLawNote();
          if (!$("#panel-edit").hidden && !(current && current.id)) preview();
          flash("New rate saved. Invoices already saved keep the tax they were saved with.", "ok");
        }).catch(function (err) { b.disabled = false; flash(err.message, "bad"); });
      });
      box.appendChild(el("p", { text: o.msg })); box.appendChild(b);
    });
    var n = state.invoices.filter(function (r) { return r.law; }).length;
    if (n) box.appendChild(el("p", { text: (n === 1 ? "1 saved invoice needs" : n + " saved invoices need") + " a tax check: a GST rule was not in force on the invoice date, or a question is still open. The amounts have not been changed. Open the ones marked “Check tax” to see why." }));
    box.hidden = !box.childNodes.length;
  }

  function renderList() {
    var tb = $("#list-table tbody");
    tb.textContent = "";
    var inv = state.invoices || [];
    $("#list-empty").hidden = inv.length > 0;
    $("#list-table").hidden = inv.length === 0;
    var n = { all: inv.length, ready: 0, irn: 0, draft: 0, rcm: 0 };
    inv.forEach(function (r) {
      if (r.status === "ready") n.ready++;
      if (r.status === "irn") n.irn++;
      if (r.status === "draft") n.draft++;
      if (r.reverseCharge) n.rcm += r.total - r.payable;
      var st = statusLabel[r.status] || [r.status, ""];
      var open = el("button", { class: "btn ghost", type: "button", text: "Open" });
      open.addEventListener("click", function () { openInvoice(r.id); });
      tb.appendChild(el("tr", {}, [
        el("td", { text: (r.docType === "INV" ? "" : r.docType + " ") + r.no }), el("td", { text: r.date }), el("td", { text: r.buyer }),
        el("td", { class: "num", "data-label": "Payable", text: rupees(r.payable) }), el("td", { "data-label": "Reverse charge", text: r.reverseCharge ? "Yes" : "" }),
        el("td", {}, [el("span", { class: "chip " + st[1], text: st[0] }), " ", r.law ? el("span", { class: "chip bad", text: "Check tax" }) : null]), el("td", {}, [open])
      ]));
    });
    var counts = $("#counts"); counts.textContent = "";
    [[n.all, "invoices"], [n.draft, "drafts with errors"], [n.ready, "ready for the IRP"], [n.irn, "with an IRN"], ["₹" + rupees(n.rcm), "GST your customers pay under RCM"]].forEach(function (c) {
      counts.appendChild(el("div", { class: "c" }, [el("div", { class: "n", text: String(c[0]) }), el("div", { class: "l", text: c[1] })]));
    });
  }

  function fillStates() {
    var sel = $("#f-handover"), keep = sel.value;
    sel.textContent = "";
    sel.appendChild(option("0", "Same state as my GSTIN"));
    Object.keys(state.states).map(Number).sort(function (a, b) { return a - b; }).forEach(function (code) {
      if (code === 99) return;
      sel.appendChild(option(String(code), String(code).padStart(2, "0") + " " + state.states[code]));
    });
    sel.value = keep || "0";
    var cr = $("#c-reason"); cr.textContent = "";
    Object.keys(state.cancelReasons).forEach(function (k) { cr.appendChild(option(k, k + " — " + state.cancelReasons[k])); });
  }

  // ---------- settings ----------
  function fillSettings() {
    $$("[data-sup]").forEach(function (i) { var v = state.supplier[i.dataset.sup]; i.value = i.hasAttribute("data-money") ? plain(v) : (v == null ? "" : v); });
    fillParams(state.params);
    $$("[data-hint]").forEach(function (h) { h.textContent = state.paramHints[h.dataset.hint]; });
  }
  function fillParams(p) {
    $$("[data-par]").forEach(function (i) {
      var v = p[i.dataset.par];
      i.value = i.hasAttribute("data-money") ? plain(v) : i.hasAttribute("data-rate") ? rateText(v) : (v == null ? "" : v);
    });
  }
  function readForm(attr) {
    var out = {};
    $$("[data-" + attr + "]").forEach(function (i) {
      var k = i.dataset[attr];
      if (i.hasAttribute("data-money")) out[k] = toPaise(i.value);
      else if (i.hasAttribute("data-rate")) out[k] = toRate(i.value);
      else if (i.hasAttribute("data-int")) out[k] = parseInt(i.value || "0", 10);
      else out[k] = i.value.trim();
    });
    return out;
  }
  $("#sup-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body;
    try { body = readForm("sup"); } catch (err) { flash(err.message, "bad"); return; }
    api("PUT", "/api/supplier", body).then(function (s) { state = s; fillSettings(); renderList(); renderLawNote(); flash("Business details saved.", "ok"); }).catch(function (err) { flash(err.message, "bad"); });
  });
  $("#par-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var body;
    try { body = readForm("par"); } catch (err) { flash(err.message, "bad"); return; }
    api("PUT", "/api/params", body).then(function (s) { state = s; fillSettings(); renderList(); renderLawNote(); flash("Figures saved.", "ok"); }).catch(function (err) { flash(err.message, "bad"); });
  });
  $("#par-reset").addEventListener("click", function () {
    var d = Object.assign({}, state.defaults, { irpPublicKeyPem: $("#p-irpPublicKeyPem").value.trim() });
    fillParams(d); flash("Defaults restored in the form — save to keep them.");
  });

  // ---------- invoice editor ----------
  function lineRow(l) {
    l = l || { kind: "gta", sac: "996511" };
    var id = "l" + (++lineSeq);
    function fld(label, name, input, hint) {
      input.id = id + "-" + name; input.dataset.line = name;
      return el("div", { class: "field" }, [el("label", { for: input.id }, [label, hint ? el("span", { class: "hint", text: " " + hint }) : null]), input]);
    }
    var kind = el("select", {}, [option("gta", "GTA freight by road", l.kind === "gta"), option("taxable", "Other service, forward charge", l.kind === "taxable"), option("exempt", "Exempt carriage", l.kind === "exempt")]);
    var sac = el("input", { type: "text", list: "sac-list", maxlength: "8", inputmode: "numeric" }); sac.value = l.sac || "";
    var desc = el("input", { type: "text" }); desc.value = l.description || "";
    var cnote = el("input", { type: "text" }); cnote.value = l.cnote || "";
    var veh = el("input", { type: "text" }); veh.value = l.vehicle || "";
    var from = el("input", { type: "text" }); from.value = l.from || "";
    var to = el("input", { type: "text" }); to.value = l.to || "";
    var amt = el("input", { type: "text", inputmode: "decimal" }); amt.value = l.amount ? plain(l.amount) : "";
    var rate = el("input", { type: "text", inputmode: "decimal", placeholder: "check current rate" }); rate.value = l.rate ? rateText(l.rate) : "";
    var ex = el("select", {}, [option("", "Choose the exemption")]);
    Object.keys(state.exemptReasons).forEach(function (k) { ex.appendChild(option(k, state.exemptReasons[k], l.exempt === k)); });
    var del = el("button", { type: "button", text: "Remove" });
    var row = el("div", { class: "line" }, [
      el("div", { class: "head" }, [el("span", { text: "Line" }), del]),
      el("div", { class: "row2" }, [fld("Kind", "kind", kind), fld("SAC", "sac", sac, "9965 / 9967")]),
      fld("Description", "description", desc),
      el("div", { class: "row2" }, [fld("Consignment note no.", "cnote", cnote), fld("Vehicle", "vehicle", veh)]),
      el("div", { class: "row2" }, [fld("From", "from", from), fld("To", "to", to)]),
      el("div", { class: "row3" }, [fld("Amount ₹", "amount", amt, "taxable value"), fld("Rate %", "rate", rate), fld("Exemption", "exempt", ex)])
    ]);
    function sync() {
      rate.closest(".field").hidden = kind.value !== "taxable";
      ex.closest(".field").hidden = kind.value !== "exempt";
      // The small-consignment exemptions are offered only for supplies before
      // they ended, and on a credit note, which follows its invoice.
      var ended = $("#inv-form").docType.value !== "CRN" && supplyDate() >= state.smallLoadsEnded;
      $$("option", ex).forEach(function (o) {
        if (/^(carriage|consignee)-limit$/.test(o.value)) o.hidden = o.disabled = ended && ex.value !== o.value;
      });
    }
    kind.addEventListener("change", sync); row.syncLine = sync; sync();
    del.addEventListener("click", function () { row.remove(); numberLines(); schedulePreview(); });
    return row;
  }
  function numberLines() { $$("#lines .line .head span").forEach(function (s, i) { s.textContent = "Line " + (i + 1); }); }

  function readInvoice() {
    var f = $("#inv-form");
    var inv = {
      id: current ? current.id : "", docType: f.docType.value, no: f.no.value.trim(), date: f.date.value,
      refNo: f.refNo.value.trim(), refDate: f.refDate.value, notes: f.notes.value.trim(),
      handoverState: parseInt(f.handoverState.value || "0", 10), ecoGoods: $("#eco-row").hidden ? "" : f.ecoGoods.value, buyer: {}, lines: []
    };
    $$("[data-buyer]").forEach(function (i) { inv.buyer[i.dataset.buyer] = i.value.trim(); });
    $$("#lines .line").forEach(function (row) {
      var l = {};
      $$("[data-line]", row).forEach(function (i) { l[i.dataset.line] = i.value.trim(); });
      l.amount = toPaise(l.amount);
      l.rate = l.kind === "taxable" ? toRate(l.rate) : 0;
      if (l.kind !== "exempt") l.exempt = "";
      inv.lines.push(l);
    });
    return inv;
  }

  function fillInvoice(inv) {
    var f = $("#inv-form");
    f.docType.value = inv.docType || "INV"; f.no.value = inv.no || ""; f.date.value = inv.date || state.today;
    f.refNo.value = inv.refNo || ""; f.refDate.value = inv.refDate || ""; f.notes.value = inv.notes || "";
    f.handoverState.value = String(inv.handoverState || 0); f.ecoGoods.value = inv.ecoGoods || "";
    var b = inv.buyer || {};
    $$("[data-buyer]").forEach(function (i) { i.value = b[i.dataset.buyer] || (i.dataset.buyer === "kind" ? "unregistered" : ""); });
    var lines = $("#lines"); lines.textContent = "";
    (inv.lines && inv.lines.length ? inv.lines : [null]).forEach(function (l) { lines.appendChild(lineRow(l)); });
    numberLines(); syncDoc();
  }
  // The day whose rules apply: the original invoice's date for a note against it.
  function supplyDate() {
    var f = $("#inv-form");
    return (f.docType.value !== "INV" && f.refDate.value) || f.date.value || state.today;
  }
  function syncDoc() {
    var f = $("#inv-form");
    $$("#lines .line").forEach(function (r) { r.syncLine(); });
    $("#ref-row").hidden = f.docType.value === "INV";
    $("#unreg-row").hidden = $("#b-gstin").value.trim() !== "";
    $("#eco-row").hidden = $("#unreg-row").hidden || $("#b-kind").value !== "unregistered" || supplyDate() < state.ecoGoodsFrom;
  }

  function newInvoice() {
    current = null;
    fillInvoice({});
    $("#edit-title").textContent = "New invoice";
    setLocked(false); renderIRN(null, null); updateButtons(null); show("edit"); preview();
  }
  function openInvoice(id) {
    api("GET", "/api/invoice?id=" + encodeURIComponent(id)).then(function (v) {
      current = v.invoice;
      fillInvoice(v.invoice);
      $("#edit-title").textContent = v.computed.title + " " + v.invoice.no;
      setLocked(!!v.invoice.irn); renderPreview(v); renderIRN(v.invoice, v); updateButtons(v); show("edit");
    }).catch(function (e) { flash(e.message, "bad"); });
  }
  function setLocked(locked) {
    $$("#inv-form input, #inv-form select, #lines button, #add-line, #save").forEach(function (i) { i.disabled = locked; });
  }
  function updateButtons(v) {
    var saved = !!(current && current.id);
    var st = v ? v.computed.status : "";
    $("#dl-json").disabled = !saved || st !== "ready";
    $("#open-pdf").disabled = !saved;
    $("#delete").disabled = !saved || !!(current && current.irn);
    // An invoice whose only fault is an ended rate may already be with the IRP: its reply can still be attached.
    var onlyLaw = !!v && v.computed.issues.every(function (i) { return i.level !== "error" || i.field === "law"; });
    $("#irn-card").hidden = !saved || st === "no-irn" || (st === "draft" && !onlyLaw);
    if (v) $("#irn-schema").textContent = v.computed.schema;
  }

  var previewTimer = null;
  function schedulePreview() { clearTimeout(previewTimer); previewTimer = setTimeout(preview, 250); }
  function preview() {
    if (current && current.irn) return;
    var inv;
    try { inv = readInvoice(); } catch (e) { renderIssues([{ level: "error", msg: e.message }]); return; }
    api("POST", "/api/preview", inv).then(renderPreview).catch(function (e) { renderIssues([{ level: "error", msg: e.message }]); });
  }
  function renderPreview(v) {
    var c = v.computed;
    $("#pv-k").textContent = c.reverseCharge ? "Amount payable to you (GST under RCM paid by the recipient)" : "Invoice value";
    $("#pv-v").textContent = "₹" + rupees(c.payable);
    $("#pv-sub").textContent = c.title + (c.fy ? " · FY " + c.fy : "") + " · " + (c.intra ? "intra-state: CGST + SGST" : "inter-state: IGST");
    var tb = $("#pv-table tbody"); tb.textContent = "";
    function row(k, val, cls) { tb.appendChild(el("tr", { class: cls || "" }, [el("td", { text: k }), el("td", { class: "num", text: rupees(val) })])); }
    (c.lines || []).forEach(function (lt, i) {
      var label = "Line " + (i + 1) + " · " + (lt.treatment === "exempt" ? "exempt" : rateText(lt.rate) + "% " + (lt.treatment === "rcm" ? "reverse charge" : "forward charge"));
      tb.appendChild(el("tr", { class: "sub" }, [el("td", { text: label, title: lt.basis }), el("td", { class: "num", text: rupees(lt.taxable) })]));
    });
    row("Taxable value", c.taxable);
    if (c.intra) { row("CGST", c.cgst); row("SGST", c.sgst); } else { row("IGST", c.igst); }
    if (c.reverseCharge) row("of which payable by the recipient (RCM)", c.rcmTax, "sub");
    row("Invoice value (as the IRP counts it)", c.total, "total");
    var a = $("#pv-appl"); a.textContent = "";
    var head = { mandatory: "IRN required", voluntary: "IRN optional", "not-applicable": "No IRN — outside e-invoicing" }[c.applicability.status] || "";
    a.appendChild(el("strong", { text: head }));
    c.applicability.reasons.forEach(function (r) { a.appendChild(el("p", { text: r })); });
    if (c.posBasis) a.appendChild(el("p", { text: c.posBasis }));
    (c.lines || []).forEach(function (lt, i) { if (lt.basis) a.appendChild(el("p", { text: "Line " + (i + 1) + ": " + lt.basis })); });
    renderIssues(c.issues);
  }
  function renderIssues(list) {
    var ul = $("#pv-issues"); ul.textContent = "";
    (list || []).forEach(function (i) { ul.appendChild(el("li", { class: i.level, text: (i.level === "error" ? "Error: " : "Check: ") + i.msg })); });
  }

  function renderIRN(inv, v) {
    var has = !!(inv && inv.irn);
    $("#irn-none").hidden = has; $("#irn-has").hidden = !has;
    if (!has) { $("#irn-reply").value = ""; return; }
    $("#irn-qr").src = "/api/qr.svg?id=" + encodeURIComponent(inv.id) + "&t=" + Date.now();
    var dl = $("#irn-dl"); dl.textContent = "";
    [["IRN", inv.irn.irn], ["Ack No", inv.irn.ackNo], ["Ack date", inv.irn.ackDt], ["Signature", inv.irn.signature], ["Attached", inv.irn.attachedAt]]
      .concat(inv.cancelled ? [["Cancelled", inv.cancelled.at + " — " + state.cancelReasons[inv.cancelled.reason] + ": " + inv.cancelled.remark]] : [])
      .forEach(function (p) { dl.appendChild(el("dt", { text: p[0] })); dl.appendChild(el("dd", { text: p[1] })); });
    $("#cancel-box").hidden = !!inv.cancelled;
    $("#cancel-hint").textContent = "The IRP cancels an IRN only within " + state.params.cancelWindowHours + " hours of the acknowledgement" +
      (v && v.cancelDeadline ? " — until " + v.cancelDeadline + "." : ".") + " Cancel it on the IRP first, then record it here. After the window, issue a credit note; the number can never be used again.";
  }

  $("#new-invoice").addEventListener("click", newInvoice);
  $("#add-line").addEventListener("click", function () { $("#lines").appendChild(lineRow(null)); numberLines(); schedulePreview(); });
  $("#inv-form").addEventListener("input", function () { syncDoc(); schedulePreview(); });
  $("#inv-form").addEventListener("change", function () { syncDoc(); schedulePreview(); });
  $("#inv-form").addEventListener("submit", function (e) {
    e.preventDefault();
    var inv;
    try { inv = readInvoice(); } catch (err) { flash(err.message, "bad"); return; }
    api("PUT", "/api/invoice", inv).then(function (v) {
      current = v.invoice; renderPreview(v); renderIRN(v.invoice, v); updateButtons(v);
      $("#edit-title").textContent = v.computed.title + " " + v.invoice.no;
      flash(v.computed.status === "draft" ? "Saved as a draft — fix the errors before making the IRP file." : "Saved.", v.computed.status === "draft" ? "" : "ok");
      return load();
    }).catch(function (err) { flash(err.message, "bad"); });
  });
  $("#dl-json").addEventListener("click", function () { if (current) location.href = "/api/irp.json?id=" + encodeURIComponent(current.id); });
  $("#open-pdf").addEventListener("click", function () { if (current) window.open("/api/invoice.pdf?id=" + encodeURIComponent(current.id), "_blank", "noopener"); });
  $("#delete").addEventListener("click", function () {
    if (!current || !confirm("Delete draft " + current.no + "?")) return;
    api("DELETE", "/api/invoice?id=" + encodeURIComponent(current.id)).then(function () { flash("Draft deleted.", "ok"); current = null; show("list"); return load(); }).catch(function (e) { flash(e.message, "bad"); });
  });
  $("#attach").addEventListener("click", function () {
    if (!current) return;
    api("POST", "/api/irn?id=" + encodeURIComponent(current.id), { response: $("#irn-reply").value }).then(function (v) {
      current = v.invoice; setLocked(true); renderPreview(v); renderIRN(v.invoice, v); updateButtons(v);
      flash("IRN attached. The invoice is now locked.", "ok"); return load();
    }).catch(function (e) {
      var extra = e.data && e.data.issues ? " " + e.data.issues.map(function (i) { return i.msg; }).join(" ") : "";
      flash(e.message + extra, "bad");
    });
  });
  $("#cancel").addEventListener("click", function () {
    if (!current) return;
    api("POST", "/api/cancel?id=" + encodeURIComponent(current.id), { reason: parseInt($("#c-reason").value, 10), remark: $("#c-remark").value })
      .then(function (v) { current = v.invoice; renderIRN(v.invoice, v); renderPreview(v); flash("Cancellation recorded.", "ok"); return load(); })
      .catch(function (e) { flash(e.message, "bad"); });
  });

  // SAC suggestions: the headings GTA freight falls under, and common 6-digit codes.
  var dlist = el("datalist", { id: "sac-list" });
  [["996511", "Road transport of goods"], ["996791", "GTA services for road transport"], ["9965", "Goods transport services"], ["9967", "Supporting services in transport"]]
    .forEach(function (s) { dlist.appendChild(el("option", { value: s[0], label: s[1] })); });
  document.body.appendChild(dlist);

  load().then(function () {
    if (!state) return;
    if (!state.supplier.gstin) { show("settings"); flash("Start with your business details — they go on every invoice."); }
  });
})();
