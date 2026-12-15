// Newsletter bundle admin pages: same-origin calls against the core
// admin API. Session cookies flow automatically; mutating calls carry
// the CSRF token from /auth/me.
(function () {
  "use strict";

  const state = { csrf: null, fingerprint: null };

  function notice(message, kind) {
    const box = document.getElementById("notice");
    if (!box) return;
    if (!message) {
      box.hidden = true;
      return;
    }
    box.hidden = false;
    box.className = "notice" + (kind ? " " + kind : "");
    box.textContent = message;
  }

  async function api(path, options) {
    const method = (options && options.method) || "GET";
    const init = { method, headers: {} };
    if (method !== "GET") {
      init.headers["Content-Type"] = "application/json";
      if (state.csrf) init.headers["X-CSRF-Token"] = state.csrf;
      init.body = JSON.stringify(options && options.body ? options.body : {});
    }
    const response = await fetch("/admin/api/v1" + path, init);
    if (response.status === 401) {
      throw new Error("Nicht eingeloggt. Bitte im Studio neu anmelden und diesen Tab neu laden.");
    }
    let data = null;
    if (response.status !== 204) {
      data = await response.json().catch(() => null);
    }
    if (!response.ok) {
      const message = data && data.error && data.error.message ? data.error.message : "HTTP " + response.status;
      throw new Error(message);
    }
    return data;
  }

  function element(id) {
    return document.getElementById(id);
  }

  function formatTime(value) {
    if (!value) return "–";
    const date = new Date(value);
    return isNaN(date) ? value : date.toLocaleString("de-DE");
  }

  function badge(status) {
    const badge = document.createElement("span");
    badge.className = "badge " + status;
    badge.textContent = status;
    return badge;
  }

  function fillTable(table, rows, cells) {
    const body = table.tBodies[0];
    body.textContent = "";
    if (!rows.length) {
      const row = body.insertRow();
      const cell = row.insertCell();
      cell.colSpan = cells.length;
      cell.className = "empty";
      cell.textContent = "– keine –";
      return;
    }
    for (const item of rows) {
      const row = body.insertRow();
      for (const cell of cells(item)) {
        row.insertCell().textContent = cell;
      }
    }
  }

  async function initAuth() {
    const me = await api("/auth/me");
    state.csrf = me.csrf_token;
    return me;
  }

  function section() {
    if (element("selection-form")) return "recipients";
    if (element("campaign-form")) return "campaigns";
    if (element("queue-form")) return "queue";
    return "overview";
  }

  function queryNumber(name) {
    const value = new URLSearchParams(location.search).get(name);
    const parsed = Number.parseInt(value, 10);
    return parsed >= 1 ? parsed : null;
  }

  function readSelection() {
    const documentID = Number.parseInt(element("document-id").value, 10);
    if (!documentID || documentID < 1) throw new Error("Bitte eine gültige E-Mail-Dokument-ID eingeben.");
    const classID = Number.parseInt(element("class-id").value, 10);
    if (!classID) throw new Error("Bitte eine Objektklasse wählen.");
    const emailField = element("email-field").value;
    if (!emailField) throw new Error("Bitte ein E-Mail-Feld wählen.");
    const selection = { class_id: classID, email_field: emailField };
    const published = element("published").value;
    if (published === "true") selection.published = true;
    if (published === "false") selection.published = false;
    const raw = element("data-filter").value.trim();
    if (raw) {
      try {
        selection.data = JSON.parse(raw);
      } catch {
        throw new Error("Der Objekt-Filter ist kein gültiges JSON.");
      }
    } else {
      selection.data = {};
    }
    return { documentID, selection };
  }

  // --- recipients page ---

  function fillEmailFields(definition) {
    const select = element("email-field");
    select.textContent = "";
    const fields = definition && definition.fields ? definition.fields : [];
    const emailFields = fields.filter((field) => field.type === "email" && !field.localized);
    if (!emailFields.length) {
      const option = document.createElement("option");
      option.value = "";
      option.textContent = "kein nicht-lokalisiertes E-Mail-Feld";
      select.appendChild(option);
      notice("Diese Klasse hat kein nicht-lokalisiertes E-Mail-Feld (Feldtyp E-Mail).", "error");
      return;
    }
    for (const field of emailFields) {
      const option = document.createElement("option");
      option.value = field.name;
      option.textContent = field.name;
      select.appendChild(option);
    }
    notice("");
  }

  function renderPreview(preview) {
    element("preview-card").hidden = false;
    element("recipient-count").textContent = preview.recipients.length;
    element("excluded-count").textContent = preview.excluded.length;
    element("duplicate-count").textContent = preview.duplicates.length;
    element("preview-summary").textContent =
      "Site " + preview.site_id + " · " + preview.recipients.length + " Empfänger, " +
      preview.excluded.length + " ausgeschlossen, " + preview.duplicates.length + " Dubletten.";
    element("fingerprint").textContent = preview.fingerprint;
    state.fingerprint = preview.fingerprint;
    fillTable(element("recipients-table"), preview.recipients, (item) => ["#" + item.object_id, item.path, item.email]);
    fillTable(element("excluded-table"), preview.excluded, (item) => ["#" + item.object_id, item.path, item.reason]);
    fillTable(element("duplicates-table"), preview.duplicates, (item) => [item.email, item.objects.map((object) => "#" + object.object_id + " " + object.path).join(", ")]);
    element("start-campaign").disabled = preview.recipients.length === 0;
  }

  async function previewRecipients() {
    const { documentID, selection } = readSelection();
    const preview = await api("/documents/" + documentID + "/newsletters/preview", { method: "POST", body: selection });
    renderPreview(preview);
    notice("Vorschau geladen. Prüfe die Liste, bevor du die Kampagne startest.", "success");
  }

  async function startCampaign() {
    const { documentID, selection } = readSelection();
    if (!state.fingerprint) {
      notice("Bitte zuerst die Vorschau laden.", "error");
      return;
    }
    const result = await api("/documents/" + documentID + "/newsletters", {
      method: "POST",
      body: Object.assign({}, selection, { fingerprint: state.fingerprint }),
    });
    notice("Kampagne #" + result.id + " gestartet. Der Versand läuft mit Drosselung im Hintergrund.", "success");
    element("start-campaign").disabled = true;
    window.open("/admin/plugins/newsletter/queue?campaign=" + result.id, "_blank");
  }

  function invalidatePreview() {
    state.fingerprint = null;
    element("fingerprint").textContent = "";
    element("preview-card").hidden = true;
    element("start-campaign").disabled = true;
  }

  async function initRecipients() {
    const documentID = queryNumber("document");
    if (documentID) element("document-id").value = documentID;
    const classes = await api("/classes");
    const select = element("class-id");
    select.textContent = "";
    const placeholder = document.createElement("option");
    placeholder.value = "";
    placeholder.textContent = "– Klasse wählen –";
    select.appendChild(placeholder);
    for (const item of classes) {
      const option = document.createElement("option");
      option.value = item.id;
      option.textContent = item.name + " (" + item.key + ")";
      select.appendChild(option);
    }
    select.addEventListener("change", () => {
      invalidatePreview();
      const classID = Number.parseInt(select.value, 10);
      if (!classID) return;
      const found = classes.find((item) => item.id === classID);
      fillEmailFields(found && found.definition);
    });
    for (const id of ["document-id", "published", "data-filter"]) {
      element(id).addEventListener("input", invalidatePreview);
    }
    element("selection-form").addEventListener("submit", (event) => {
      event.preventDefault();
      previewRecipients().catch((error) => notice(error.message, "error"));
    });
    element("start-campaign").addEventListener("click", () => {
      startCampaign().catch((error) => notice(error.message, "error"));
    });
  }

  // --- campaigns page ---

  function campaignCard(campaign) {
    const template = element("campaign-template");
    const card = template.content.cloneNode(true);
    card.querySelector(".campaign-id").textContent = campaign.id;
    card.querySelector(".badge").replaceWith(badge(campaign.status));
    const reason = card.querySelector(".pause-reason");
    if (campaign.pause_reason) {
      reason.textContent = "Grund: " + campaign.pause_reason;
      reason.className = "pause-reason paused-flag";
    }
    card.querySelector(".meta").textContent =
      "Site " + campaign.site_id + " · Dokument " + (campaign.document_id || "gelöscht") +
      " · angelegt " + formatTime(campaign.created_at) + " · geändert " + formatTime(campaign.updated_at);
    if (campaign.mirror_object_id) {
      const link = document.createElement("a");
      link.href = "/admin/objects/" + campaign.mirror_object_id;
      link.target = "_blank";
      link.textContent = "Kampagnen-Objekt #" + campaign.mirror_object_id + " öffnen";
      card.querySelector(".meta").after(link);
    }
    const counts = {};
    for (const delivery of campaign.deliveries || []) {
      counts[delivery.status] = (counts[delivery.status] || 0) + 1;
    }
    const summary = Object.keys(counts).sort().map((status) => counts[status] + "× " + status).join(", ");
    card.querySelector(".status-counts").textContent = summary ? "Versand: " + summary : "Keine Versandposten.";
    const pause = card.querySelector(".action-pause");
    const resume = card.querySelector(".action-resume");
    pause.disabled = campaign.status !== "running";
    resume.disabled = campaign.status !== "paused";
    const queueLink = card.querySelector(".button-link");
    queueLink.href = "/admin/plugins/newsletter/queue?campaign=" + campaign.id;
    pause.addEventListener("click", () => {
      api("/newsletters/" + campaign.id + "/pause", { method: "POST" })
        .then(() => loadCampaigns())
        .catch((error) => notice(error.message, "error"));
    });
    resume.addEventListener("click", () => {
      api("/newsletters/" + campaign.id + "/resume", { method: "POST" })
        .then(() => loadCampaigns())
        .catch((error) => notice(error.message, "error"));
    });
    return card;
  }

  async function loadCampaigns() {
    const documentID = Number.parseInt(element("document-id").value, 10);
    if (!documentID || documentID < 1) {
      notice("Bitte eine gültige E-Mail-Dokument-ID eingeben.", "error");
      return;
    }
    const campaigns = await api("/documents/" + documentID + "/newsletters");
    const list = element("campaign-list");
    list.textContent = "";
    if (!campaigns.length) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = "Noch keine Kampagnen für dieses Dokument.";
      list.appendChild(empty);
      return;
    }
    for (const campaign of campaigns) {
      list.appendChild(campaignCard(campaign));
    }
    notice(campaigns.length + " Kampagnen geladen.", "success");
  }

  function initCampaigns() {
    const documentID = queryNumber("document");
    if (documentID) {
      element("document-id").value = documentID;
      loadCampaigns().catch((error) => notice(error.message, "error"));
    }
    element("campaign-form").addEventListener("submit", (event) => {
      event.preventDefault();
      loadCampaigns().catch((error) => notice(error.message, "error"));
    });
  }

  // --- queue page ---

  function deliveryCard(campaignID, delivery) {
    const template = element("delivery-template");
    const card = template.content.cloneNode(true);
    card.querySelector(".recipient").textContent = delivery.recipient;
    card.querySelector(".badge").replaceWith(badge(delivery.status));
    const meta = [];
    if (delivery.path) meta.push(delivery.path);
    if (delivery.class_name) meta.push(delivery.class_name);
    if (delivery.object_id) meta.push("#" + delivery.object_id);
    card.querySelector(".meta").textContent = meta.join(" · ");
    const attempts = card.querySelector(".attempts");
    for (const attempt of delivery.attempts || []) {
      const item = document.createElement("li");
      const when = formatTime(attempt.completed_at || attempt.started_at);
      item.textContent = attempt.status + " · " + when;
      if (attempt.error) {
        const detail = document.createElement("span");
        detail.className = "error";
        detail.textContent = " · " + attempt.error;
        item.appendChild(detail);
      }
      attempts.appendChild(item);
    }
    if (!delivery.attempts || !delivery.attempts.length) {
      const item = document.createElement("li");
      item.textContent = "noch kein Versandversuch";
      attempts.appendChild(item);
    }
    const retryable = delivery.status === "failed" || delivery.status === "unknown";
    const checkbox = card.querySelector(".ack-duplicate");
    const button = card.querySelector(".action-retry");
    if (!retryable) {
      checkbox.parentElement.remove();
      button.remove();
    } else {
      button.disabled = true;
      checkbox.addEventListener("change", () => {
        button.disabled = !checkbox.checked;
      });
      button.addEventListener("click", () => {
        api("/newsletters/" + campaignID + "/deliveries/" + delivery.id + "/retry", {
          method: "POST",
          body: { acknowledge_duplicate: true },
        })
          .then(() => loadQueue())
          .catch((error) => notice(error.message, "error"));
      });
    }
    return card;
  }

  async function loadQueue() {
    const campaignID = Number.parseInt(element("campaign-id").value, 10);
    if (!campaignID || campaignID < 1) {
      notice("Bitte eine gültige Kampagnen-ID eingeben.", "error");
      return;
    }
    const campaign = await api("/newsletters/" + campaignID);
    const list = element("campaign-details");
    list.textContent = "";
    const header = document.createElement("article");
    header.className = "card campaign";
    const title = document.createElement("h3");
    title.textContent = "Kampagne #" + campaign.id + " ";
    title.appendChild(badge(campaign.status));
    const meta = document.createElement("p");
    meta.className = "meta";
    meta.textContent = "Site " + campaign.site_id + " · Dokument " + (campaign.document_id || "gelöscht") +
      " · angelegt " + formatTime(campaign.created_at) + " · geändert " + formatTime(campaign.updated_at) +
      (campaign.pause_reason ? " · Pausengrund: " + campaign.pause_reason : "");
    header.appendChild(title);
    header.appendChild(meta);
    list.appendChild(header);
    if (!(campaign.deliveries || []).length) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = "Keine Versandposten.";
      list.appendChild(empty);
      return;
    }
    for (const delivery of campaign.deliveries) {
      list.appendChild(deliveryCard(campaign.id, delivery));
    }
    notice("Kampagne #" + campaign.id + " geladen.", "success");
  }

  function initQueue() {
    const campaignID = queryNumber("campaign");
    if (campaignID) {
      element("campaign-id").value = campaignID;
      loadQueue().catch((error) => notice(error.message, "error"));
    }
    element("queue-form").addEventListener("submit", (event) => {
      event.preventDefault();
      loadQueue().catch((error) => notice(error.message, "error"));
    });
    element("refresh").addEventListener("click", () => {
      loadQueue().catch((error) => notice(error.message, "error"));
    });
  }

  async function main() {
    if (section() === "overview") return;
    try {
      await initAuth();
    } catch (error) {
      notice(error.message + " (Neu anmelden: Studio-Profil → Abmelden/Anmelden.)", "error");
      return;
    }
    const current = section();
    if (current === "recipients") return initRecipients();
    if (current === "campaigns") return initCampaigns();
    if (current === "queue") return initQueue();
  }

  main();
})();
