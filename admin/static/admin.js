// Newsletter bundle admin pages. All newsletter calls go to the API of
// the bundle, only session and class list come from the core. Session
// cookies flow automatically; mutating calls carry the CSRF token.
(function () {
  "use strict";

  const API = "/admin/plugins/newsletter/api";
  const state = { csrf: null, fingerprint: null };

  const labels = document.getElementById("newsletter-labels").dataset;
  const STATUS = {
    draft: labels.draft, scheduled: labels.scheduled, running: labels.running, paused: labels.paused, completed: labels.completed, cancelled: labels.cancelled,
    pending: labels.pending, sending: labels.sending, sent: labels.sent, failed: labels.failed, unknown: labels.unknown, skipped: labels.skipped,
  };
  const REASON = {
    manual: labels.reasonManual, unscheduled: labels.reasonUnscheduled, failures: labels.reasonFailures,
    failed: labels.reasonFailed, unknown: labels.reasonUnknown,
    "send interrupted": labels.reasonInterrupted, "explicit retry": labels.reasonRetry,
  };
  const EXCLUDED = { invalid_email: labels.invalid, unconfirmed_consent: labels.missing };

  // fill replaces the {name} placeholders of a translated sentence.
  function fill(text, values) {
    for (const [name, value] of Object.entries(values)) text = text.replaceAll("{" + name + "}", () => value);
    return text;
  }

  function element(id) {
    return document.getElementById(id);
  }

  function notice(message, kind) {
    const box = element("notice");
    if (!box) return;
    box.hidden = !message;
    box.className = "plugin-notice is-" + (kind || "info");
    box.textContent = message || "";
  }

  // Asks in the dialog of the Studio (bridge action "confirm"). The Studio
  // shows this page in a frame that blocks window.confirm.
  function confirmDialog(message) {
    if (window.parent === window) return Promise.resolve(window.confirm(message));
    return new Promise((resolve) => {
      const nonce = Date.now() + "-" + Math.random().toString(36).slice(2);
      function onReply(event) {
        const data = event.data;
        if (event.origin !== window.location.origin || event.source !== window.parent) return;
        if (!data || data["tonkago-bridge"] !== true || data.reply !== nonce) return;
        window.removeEventListener("message", onReply);
        if (!data.ok) notice(data.message || "", "error");
        resolve(data.ok === true && data.payload === true);
      }
      window.addEventListener("message", onReply);
      window.parent.postMessage({
        "tonkago-bridge": true, version: 1, action: "confirm", nonce,
        payload: { message, danger: true },
      }, window.location.origin);
    });
  }

  function fail(error) {
    notice(error.message, "error");
  }

  async function request(url, options) {
    const method = (options && options.method) || "GET";
    const init = { method, headers: {} };
    if (method !== "GET") {
      init.headers["Content-Type"] = "application/json";
      if (state.csrf) init.headers["X-CSRF-Token"] = state.csrf;
      init.body = JSON.stringify((options && options.body) || {});
    }
    const response = await fetch(url, init);
    if (response.status === 401 || response.redirected) {
      throw new Error(labels.notLoggedIn);
    }
    const data = await response.json().catch(() => null);
    if (!response.ok) {
      throw new Error(data && data.error && data.error.message ? data.error.message : "HTTP " + response.status);
    }
    return data;
  }

  const api = (path, options) => request(API + path, options);
  const post = (path, body) => api(path, { method: "POST", body });

  function formatTime(value) {
    if (!value) return "–";
    const date = new Date(value);
    return isNaN(date) ? value : date.toLocaleString(document.documentElement.lang, { dateStyle: "medium", timeStyle: "short" });
  }

  // Lower bound of the sending time at the hourly limit.
  function duration(mails, perHour) {
    const minutes = Math.ceil((mails / perHour) * 60);
    const [amount, unit] = minutes < 60 ? [minutes, "minute"]
      : minutes < 2880 ? [Math.round(minutes / 60), "hour"] : [Math.round(minutes / 1440), "day"];
    return new Intl.NumberFormat(document.documentElement.lang, { style: "unit", unit, unitDisplay: "long" }).format(Math.max(1, amount));
  }

  function badge(status) {
    const node = document.createElement("span");
    node.className = "badge " + status;
    node.textContent = STATUS[status] || status;
    return node;
  }

  function option(value, text) {
    const node = document.createElement("option");
    node.value = value;
    node.textContent = text;
    return node;
  }

  function emptyNote(text) {
    const node = document.createElement("p");
    node.className = "empty";
    node.textContent = text;
    return node;
  }

  function fillTable(table, rows, cells) {
    const body = table.tBodies[0];
    body.textContent = "";
    if (!rows.length) {
      const cell = body.insertRow().insertCell();
      cell.colSpan = table.tHead.rows[0].cells.length;
      cell.className = "empty";
      cell.textContent = labels.empty;
      return;
    }
    for (const item of rows) {
      const row = body.insertRow();
      for (const cell of cells(item)) row.insertCell().textContent = cell;
    }
  }

  function queryNumber(name) {
    const parsed = Number.parseInt(new URLSearchParams(location.search).get(name), 10);
    return parsed >= 1 ? parsed : null;
  }

  // sendAt reads a datetime-local input as an absolute time.
  function sendAt(input) {
    const date = new Date(input.value);
    if (!input.value || isNaN(date)) throw new Error(labels.needTime);
    if (date <= new Date()) throw new Error(labels.needFuture);
    return date.toISOString();
  }

  // localInput formats a date for a datetime-local input.
  function localInput(date) {
    return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
  }

  async function fillDocuments(select, placeholder) {
    const documents = await api("/documents");
    select.textContent = "";
    select.appendChild(option("", placeholder));
    for (const item of documents) {
      select.appendChild(option(item.id, item.path + " (#" + item.id + (item.published ? ")" : ", " + labels.unpublished + ")")));
    }
    const wanted = queryNumber("document");
    if (wanted && documents.some((item) => item.id === wanted)) select.value = wanted;
  }

  // --- recipients page ---

  function readSelection() {
    const documentID = Number.parseInt(element("document-id").value, 10);
    if (!documentID) throw new Error(labels.needDocument);
    const classID = Number.parseInt(element("class-id").value, 10);
    if (!classID) throw new Error(labels.needClass);
    const emailField = element("email-field").value;
    if (!emailField) throw new Error(labels.needEmailField);
    const selection = { smtp_profile: element("smtp-profile").value, document_id: documentID, class_id: classID, email_field: emailField };
    const published = element("published").value;
    if (published) selection.published = published === "true";
    const raw = element("data-filter").value.trim();
    if (raw) {
      try {
        selection.data = JSON.parse(raw);
      } catch {
        throw new Error(labels.badFilter);
      }
    }
    return selection;
  }

  function fillEmailFields(definition) {
    const select = element("email-field");
    select.textContent = "";
    const fields = ((definition && definition.fields) || []).filter((field) => field.type === "email" && !field.localized);
    if (!fields.length) {
      select.appendChild(option("", labels.noEmailField));
      notice(labels.classWithoutEmail, "error");
      return;
    }
    for (const field of fields) select.appendChild(option(field.name, field.title || field.name));
    notice("");
  }

  function invalidatePreview() {
    state.fingerprint = null;
    element("preview-card").hidden = true;
  }

  function renderPreview(preview) {
    const count = preview.recipients.length;
    state.fingerprint = preview.fingerprint;
    element("preview-card").hidden = false;
    element("recipient-count").textContent = count;
    element("excluded-count").textContent = preview.excluded.length;
    element("duplicate-count").textContent = preview.duplicates.length;
    element("preview-summary").textContent = count
      ? labels.recipients + " · " + count + " · " + labels.limit + " · " + preview.hourly_limit +
        " · " + labels.estimate + " · " + duration(count, preview.hourly_limit)
      : labels.noConsent;
    fillTable(element("recipients-table"), preview.recipients, (item) => ["#" + item.object_id, item.path, item.email]);
    fillTable(element("excluded-table"), preview.excluded, (item) => ["#" + item.object_id, item.path, EXCLUDED[item.reason] || item.reason]);
    fillTable(element("duplicates-table"), preview.duplicates, (item) => [item.email, item.objects.map((object) => "#" + object.object_id + " " + object.path).join(", ")]);
    element("start-form").hidden = count === 0;
  }

  async function previewRecipients() {
    renderPreview(await post("/preview", readSelection()));
    notice(labels.preview, "success");
  }

  async function startCampaign() {
    if (!state.fingerprint) throw new Error(labels.needPreview);
    const later = document.querySelector('input[name="send-mode"]:checked').value === "later";
    const body = Object.assign(readSelection(), { fingerprint: state.fingerprint });
    if (later) body.send_at = sendAt(element("send-at"));
    element("start-campaign").disabled = true;
    try {
      const result = await post("/campaigns", body);
      location.href = "/admin/plugins/newsletter/campaigns?campaign=" + result.id;
    } finally {
      element("start-campaign").disabled = false;
    }
  }

  let profileRequest = 0;
  async function updateProfiles(save) {
    const requestID = ++profileRequest;
    const document_id = Number(element("document-id").value);
    const select = element("smtp-profile");
    const key = select.value;
    select.length = 2;
    select.value = "";
    element("smtp-wrap").hidden = element("smtp-save").hidden = true;
    invalidatePreview();
    if (!document_id) return;
    const body = {document_id};
    if (save) body.save = key === "@site" ? "" : key;
    const result = await post("/profiles", body);
    if (requestID !== profileRequest) return;
    const names = result.profiles || [];
    if (names.length < 2) return;
    for (const name of names) select.appendChild(option(name, name));
    const inherit = select.options[0];
    if (!inherit.dataset.label) inherit.dataset.label = inherit.textContent;
    inherit.textContent = inherit.dataset.label + (names.includes(result.current) ? " · " + result.current : "");
    element("smtp-wrap").hidden = false;
    element("smtp-save").hidden = !result.admin;
    element("smtp-save").disabled = true;
  }

  async function initRecipients() {
    const [classes] = await Promise.all([
      request("/admin/api/v1/classes"),
      fillDocuments(element("document-id"), labels.selectDocument),
    ]);
    element("document-id").addEventListener("change", () => updateProfiles(false).catch(fail));
    element("smtp-profile").addEventListener("change", () => {
      invalidatePreview();
      element("smtp-save").disabled = !element("smtp-profile").value;
    });
    element("smtp-save").addEventListener("click", () => updateProfiles(true).catch(fail));
    await updateProfiles(false);
    const select = element("class-id");
    select.textContent = "";
    select.appendChild(option("", labels.selectClass));
    for (const item of classes) select.appendChild(option(item.id, item.name + " (" + item.key + ")"));
    select.addEventListener("change", () => {
      invalidatePreview();
      const found = classes.find((item) => String(item.id) === select.value);
      if (found) fillEmailFields(found.definition);
    });
    for (const id of ["document-id", "email-field", "published", "data-filter"]) {
      element(id).addEventListener("input", invalidatePreview);
    }
    element("selection-form").addEventListener("submit", (event) => {
      event.preventDefault();
      previewRecipients().catch(fail);
    });
    const tomorrow = new Date(Date.now() + 86400000);
    tomorrow.setHours(9, 0, 0, 0);
    element("send-at").value = localInput(tomorrow);
    for (const radio of document.querySelectorAll('input[name="send-mode"]')) {
      radio.addEventListener("change", () => {
        const later = radio.value === "later";
        element("send-at").disabled = !later;
        element("start-campaign").textContent = later ? labels.schedule : labels.start;
      });
    }
    element("start-form").addEventListener("submit", (event) => {
      event.preventDefault();
      startCampaign().catch(fail);
    });
  }

  // --- campaigns page ---

  function runAction(id, action, body, done) {
    post("/campaigns/" + id + "/" + action, body)
      .then(() => loadCampaigns())
      .then(() => notice(fill(done, { id }), "success"))
      .catch(fail);
  }

  function campaignCard(campaign) {
    const card = element("campaign-template").content.cloneNode(true);
    const find = (selector) => card.querySelector(selector);
    const is = (...states) => states.includes(campaign.status);
    find(".campaign-title").textContent = (campaign.subject || labels.campaign) + " (#" + campaign.id + ")";
    find(".badge").replaceWith(badge(campaign.status));
    if (campaign.pause_reason && is("paused")) {
      find(".pause-reason").textContent = REASON[campaign.pause_reason] || campaign.pause_reason;
    }
    find(".meta").textContent = labels.document + " " + (campaign.document_id ? "#" + campaign.document_id : labels.deleted) +
      " · " + labels.created + " " + formatTime(campaign.created_at) + " · " + labels.updated + " " + formatTime(campaign.updated_at);
    if (is("scheduled")) find(".schedule-info").textContent = labels.scheduledFor + " " + formatTime(campaign.scheduled_at);
    const counts = campaign.counts || {};
    const total = Object.values(counts).reduce((sum, count) => sum + count, 0);
    const done = total - (counts.pending || 0) - (counts.sending || 0);
    const progress = find("progress");
    progress.max = total || 1;
    progress.value = done;
    find(".status-counts").textContent = Object.keys(counts).sort().map((status) => counts[status] + " " + (STATUS[status] || status)).join(" · ");

    const show = (selector, visible, handler) => {
      const button = find(selector);
      if (!visible) { button.remove(); return; }
      button.addEventListener("click", handler);
    };
    show(".action-pause", is("running"), () => runAction(campaign.id, "pause", null, labels.campaignPaused));
    show(".action-resume", is("paused", "scheduled"), () => runAction(campaign.id, "resume", null, labels.campaignResumed));
    if (is("scheduled")) find(".action-resume").textContent = labels.start;
    show(".action-unschedule", is("scheduled"), () => runAction(campaign.id, "unschedule", null, labels.campaignUnscheduled));
    show(".action-cancel", is("draft", "scheduled", "running", "paused"), async () => {
      const open = counts.pending || 0;
      if (!(await confirmDialog(fill(labels.confirmCancel, { id: campaign.id, count: open })))) return;
      runAction(campaign.id, "cancel", null, labels.campaignCancelled);
    });
    const schedule = find(".schedule-form");
    if (is("paused", "scheduled")) {
      const input = schedule.querySelector("input");
      const base = campaign.scheduled_at && new Date(campaign.scheduled_at) > new Date() ? new Date(campaign.scheduled_at) : new Date(Date.now() + 3600000);
      input.value = localInput(base);
      schedule.querySelector("button").textContent = is("scheduled") ? labels.changeTime : labels.plan;
      schedule.addEventListener("submit", (event) => {
        event.preventDefault();
        try {
          runAction(campaign.id, "schedule", { send_at: sendAt(input) }, labels.campaignRescheduled);
        } catch (error) {
          fail(error);
        }
      });
    } else {
      schedule.remove();
    }
    find(".queue-link").href = "/admin/plugins/newsletter/queue?campaign=" + campaign.id;
    const mirror = find(".mirror-link");
    if (campaign.mirror_object_id) mirror.href = "/admin/objects/" + campaign.mirror_object_id; else mirror.remove();
    return card;
  }

  async function loadCampaigns() {
    const documentID = element("document-id").value;
    const campaigns = await api("/campaigns" + (documentID ? "?document=" + documentID : ""));
    const list = element("campaign-list");
    list.textContent = "";
    if (!campaigns.length) list.appendChild(emptyNote(labels.none));
    for (const campaign of campaigns) list.appendChild(campaignCard(campaign));
    return campaigns;
  }

  async function initCampaigns() {
    await fillDocuments(element("document-id"), labels.allDocuments);
    element("document-id").addEventListener("change", () => loadCampaigns().catch(fail));
    element("refresh").addEventListener("click", () => loadCampaigns().catch(fail));
    const campaigns = await loadCampaigns();
    const created = campaigns.find((item) => item.id === queryNumber("campaign"));
    if (created) {
      notice(created.status === "scheduled"
        ? fill(labels.campaignPlanned, { time: formatTime(created.scheduled_at) })
        : labels.campaignStarted, "success");
    }
  }

  // --- queue page ---

  function deliveryCard(campaign, delivery) {
    const card = element("delivery-template").content.cloneNode(true);
    card.querySelector(".recipient").textContent = delivery.recipient;
    card.querySelector(".badge").replaceWith(badge(delivery.status));
    card.querySelector(".meta").textContent = [delivery.path, delivery.class_name, delivery.object_id && "#" + delivery.object_id].filter(Boolean).join(" · ");
    const attempts = card.querySelector(".attempts");
    for (const attempt of delivery.attempts) {
      const item = document.createElement("li");
      item.textContent = (STATUS[attempt.status] || attempt.status) + " · " + formatTime(attempt.completed_at || attempt.started_at);
      if (attempt.error) {
        const detail = document.createElement("span");
        detail.className = "error";
        detail.textContent = " · " + attempt.error;
        item.appendChild(detail);
      }
      attempts.appendChild(item);
    }
    const retry = card.querySelector(".retry-row");
    if (!["failed", "unknown"].includes(delivery.status) || !["paused", "completed"].includes(campaign.status)) {
      retry.remove();
      return card;
    }
    const checkbox = retry.querySelector("input");
    const button = retry.querySelector("button");
    checkbox.addEventListener("change", () => { button.disabled = !checkbox.checked; });
    button.addEventListener("click", () => {
      post("/campaigns/" + campaign.id + "/deliveries/" + delivery.id + "/retry", { acknowledge_duplicate: true })
        .then(() => loadQueue())
        .then(() => notice(labels.retryQueued, "success"))
        .catch(fail);
    });
    return card;
  }

  async function loadQueue() {
    const id = element("campaign-id").value;
    const list = element("campaign-details");
    list.textContent = "";
    if (!id) return;
    const campaign = await api("/campaigns/" + id);
    const header = document.createElement("p");
    header.className = "queue-head";
    header.append(badge(campaign.status), " " + fill(labels.createdAt, { time: formatTime(campaign.created_at) }) +
      (campaign.status === "scheduled" ? " · " + fill(labels.sendingFrom, { time: formatTime(campaign.scheduled_at) }) : "") +
      (campaign.status === "paused" && campaign.pause_reason ? " · " + (REASON[campaign.pause_reason] || campaign.pause_reason) : ""));
    list.appendChild(header);
    if (!campaign.deliveries.length) list.appendChild(emptyNote(labels.noMails));
    for (const delivery of campaign.deliveries) list.appendChild(deliveryCard(campaign, delivery));
  }

  async function initQueue() {
    const select = element("campaign-id");
    const campaigns = await api("/campaigns");
    select.textContent = "";
    select.appendChild(option("", campaigns.length ? labels.chooseCampaign : labels.noCampaigns));
    for (const item of campaigns) {
      select.appendChild(option(item.id, "#" + item.id + " " + item.subject + " (" + (STATUS[item.status] || item.status) + ")"));
    }
    const wanted = queryNumber("campaign");
    if (wanted && campaigns.some((item) => item.id === wanted)) select.value = wanted;
    select.addEventListener("change", () => loadQueue().catch(fail));
    element("refresh").addEventListener("click", () => loadQueue().catch(fail));
    await loadQueue();
  }

  // --- sending settings ---

  function queueText(queue) {
    const next = queue.next_send_at ? " " + fill(labels.nextMail, { time: formatTime(queue.next_send_at) }) : "";
    const waiting = (text) => fill(text, { count: queue.pending });
    switch (queue.state) {
      case "off": return labels.queueOff;
      case "no_smtp": return labels.queueNoSmtp;
      case "window": return waiting(labels.queueWindow) + next;
      case "daily_limit": return waiting(labels.queueDailyLimit);
      case "sending": return waiting(labels.queueSending) + next;
      default: return labels.queueEmpty;
    }
  }

  function renderSettings(data) {
    const settings = data.settings;
    element("hourly-limit").value = settings.hourly_limit;
    element("daily-limit").value = settings.daily_limit;
    element("window-from").value = settings.window_from;
    element("window-to").value = settings.window_to === "24:00" ? "23:59" : settings.window_to;
    element("weekdays-only").checked = settings.weekdays_only;
    element("timezone").value = settings.timezone;
    element("failure-limit").value = settings.failure_limit;
    element("queue-state").textContent = queueText(data.queue);
    element("sent-day").textContent = fill(labels.sentDay, { count: data.queue.sent_day });
    describeSpeed();
  }

  function describeSpeed() {
    const perHour = Number(element("hourly-limit").value);
    if (!(perHour >= 1)) { element("speed-hint").textContent = ""; return; }
    const gap = 3600 / perHour;
    const [amount, unit] = gap >= 60 ? [gap / 60, "minute"] : [gap, "second"];
    const interval = new Intl.NumberFormat(document.documentElement.lang, { style: "unit", unit, unitDisplay: "long", maximumFractionDigits: 1 }).format(amount);
    element("speed-hint").textContent = fill(labels.speed, { interval, duration: duration(1000, perHour) });
  }

  async function initSettings() {
    element("hourly-limit").addEventListener("input", describeSpeed);
    const zones = element("timezones");
    if (Intl.supportedValuesOf) for (const zone of Intl.supportedValuesOf("timeZone")) zones.appendChild(option(zone, zone));
    element("settings-form").addEventListener("submit", (event) => {
      event.preventDefault();
      api("/settings", {
        method: "PUT",
        body: {
          hourly_limit: Number(element("hourly-limit").value),
          daily_limit: Number(element("daily-limit").value),
          window_from: element("window-from").value,
          window_to: element("window-to").value,
          weekdays_only: element("weekdays-only").checked,
          timezone: element("timezone").value.trim(),
          failure_limit: Number(element("failure-limit").value),
        },
      }).then((data) => {
        renderSettings(data);
        notice(labels.saved, "success");
      }).catch(fail);
    });
    renderSettings(await api("/settings"));
  }

  async function main() {
    const pages = {
      "selection-form": initRecipients, "campaign-list": initCampaigns, "campaign-details": initQueue, "settings-form": initSettings,
    };
    const key = Object.keys(pages).find((id) => element(id));
    if (!key) return;
    try {
      state.csrf = (await request("/admin/api/v1/auth/me")).csrf_token;
      await pages[key]();
    } catch (error) {
      fail(error);
    }
  }

  main();
})();
