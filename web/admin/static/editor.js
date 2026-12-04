(function () {
  "use strict";

  var form = document.getElementById("content-form");
  var markdown = document.getElementById("markdown");
  var holder = document.getElementById("vditor");
  if (!form || !markdown || !holder) return;

  var csrfMeta = document.querySelector('meta[name="csrf-token"]');
  var csrf = csrfMeta ? csrfMeta.getAttribute("content") : "";
  var formatSelect = form.querySelector('select[name="format"]');
  var vditor = null;
  var mode = formatSelect ? formatSelect.value : "markdown";

  function sync() {
    if (mode === "markdown" && vditor) markdown.value = vditor.getValue();
  }

  function ensureVditor() {
    if (vditor || !window.Vditor) return;
    holder.style.display = "";
    vditor = new window.Vditor(holder, {
      cdn: "/admin/static/vditor",
      mode: "ir",
      lang: "zh_CN",
      value: markdown.value,
      height: 540,
      minHeight: 420,
      cache: { enable: false },
      placeholder: "用 Markdown 写作，输入 / 插入内容。",
      preview: { hljs: { enable: true, style: "github", lineNumber: false } },
      upload: {
        url: "/admin/api/media",
        fieldName: "image",
        multiple: false,
        withCredentials: true,
        headers: { "X-CSRF-Token": csrf },
        format: function (files, responseText) {
          var name = files && files.length ? files[0].name : "file";
          var result = null;
          try {
            result = JSON.parse(responseText);
          } catch (error) {
            result = null;
          }
          var succMap = {};
          if (result && result.success && result.file && result.file.url) {
            succMap[name] = result.file.url;
            return JSON.stringify({ code: 0, msg: "", data: { errFiles: [], succMap: succMap } });
          }
          return JSON.stringify({
            code: 1,
            msg: (result && result.error) || "上传失败",
            data: { errFiles: [name], succMap: succMap }
          });
        }
      },
      input: sync,
      after: sync
    });
  }

  function showMarkdown() {
    markdown.style.display = "none";
    holder.style.display = "";
    ensureVditor();
    if (vditor) vditor.setValue(markdown.value);
  }

  function showHTML() {
    if (vditor) markdown.value = vditor.getValue();
    holder.style.display = "none";
    markdown.style.display = "block";
    markdown.focus();
  }

  function applyMode(next) {
    mode = next;
    if (mode === "html") {
      showHTML();
    } else {
      showMarkdown();
    }
  }

  if (formatSelect) {
    formatSelect.addEventListener("change", function () {
      applyMode(formatSelect.value);
    });
  }

  form.addEventListener("submit", sync);
  applyMode(formatSelect ? formatSelect.value : "markdown");
})();
