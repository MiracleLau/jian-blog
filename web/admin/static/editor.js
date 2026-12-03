(function () {
  "use strict";

  var form = document.getElementById("content-form");
  var markdown = document.getElementById("markdown");
  var holder = document.getElementById("vditor");
  if (!form || !markdown || !holder || !window.Vditor) return;

  var csrfMeta = document.querySelector('meta[name="csrf-token"]');
  var csrf = csrfMeta ? csrfMeta.getAttribute("content") : "";

  function sync() {
    if (vditor) markdown.value = vditor.getValue();
  }

  var vditor = new window.Vditor(holder, {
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

  form.addEventListener("submit", sync);
})();
