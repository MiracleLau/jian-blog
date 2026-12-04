(function () {
  "use strict";

  var form = document.getElementById("content-form");
  if (!form) return;
  var url = form.getAttribute("data-autosave");
  if (!url) return;

  var state = document.getElementById("autosave-state");
  if (state) state.textContent = "自动保存已开启";
  var versionInput = form.querySelector('input[name="version"]');
  var titleInput = form.querySelector('input[name="title"]');
  var formatSelect = form.querySelector('select[name="format"]');
  var markdown = document.getElementById("markdown");
  var csrfMeta = document.querySelector('meta[name="csrf-token"]');
  var csrf = csrfMeta ? csrfMeta.getAttribute("content") : "";
  var lastSaved = "";
  var saving = false;
  var stopped = false;

  function bodyValue() {
    return Promise.resolve(markdown ? markdown.value : "");
  }

  function formatValue() {
    return formatSelect ? formatSelect.value : "";
  }

  function show(text, kind) {
    if (!state) return;
    state.textContent = text;
    state.setAttribute("data-kind", kind || "");
  }

  function save() {
    if (saving || stopped) return;
    bodyValue().then(function (body) {
      var payload = new FormData();
      payload.append("version", versionInput ? versionInput.value : "0");
      payload.append("title", titleInput ? titleInput.value : "");
      payload.append("markdown", body);
      payload.append("format", formatValue());
      var fingerprint = body + "|" + (titleInput ? titleInput.value : "") + "|" + formatValue();
      if (fingerprint === lastSaved) return;
      saving = true;
      show("正在自动保存…", "busy");
      fetch(url, {
        method: "POST",
        body: payload,
        credentials: "same-origin",
        headers: { "X-CSRF-Token": csrf, "X-Requested-With": "fetch" }
      }).then(function (response) {
        return response.json().catch(function () { return {}; }).then(function (data) {
          if (response.status === 409) {
            stopped = true;
            show("内容已在其他地方修改，自动保存已停止。", "error");
            return;
          }
          if (!response.ok || !data.ok) {
            show("自动保存失败，稍后重试。", "error");
            return;
          }
          lastSaved = fingerprint;
          if (versionInput && data.version) versionInput.value = data.version;
          show("已自动保存 " + data.savedAt, "ok");
        });
      }).catch(function () {
        show("网络中断，自动保存失败。", "error");
      }).then(function () {
        saving = false;
      });
    });
  }

  setInterval(save, 30000);
  window.addEventListener("beforeunload", function (event) {
    if (!stopped && (lastSaved === "" || saving)) return;
    // Keep the browser's own unsaved-changes prompt conservative.
    void event;
  });
  document.addEventListener("visibilitychange", function () {
    if (document.visibilityState === "hidden") save();
  });
})();
