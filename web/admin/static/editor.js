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
    if (mode === "markdown" && vditor && vditor.vditor) markdown.value = vditor.getValue();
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
    if (vditor && vditor.vditor) vditor.setValue(markdown.value);
  }

  function showHTML() {
    if (vditor && vditor.vditor) markdown.value = vditor.getValue();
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

  function setupCoverPicker() {
    var input = form.querySelector('input[name="cover"]');
    var preview = document.getElementById("cover-preview");
    var previewImg = preview ? preview.querySelector("img") : null;
    var pick = document.getElementById("cover-pick");
    var clear = document.getElementById("cover-clear");
    var dialog = document.getElementById("cover-dialog");
    var grid = document.getElementById("cover-grid");
    var more = document.getElementById("cover-more");
    var status = document.getElementById("cover-dialog-status");
    var upload = document.getElementById("cover-upload");
    if (!input || !pick || !dialog || !grid) return;

    var page = 0;
    var pages = 0;
    var loading = false;

    function setStatus(text) {
      if (status) status.textContent = text;
    }

    function showPreview() {
      var value = input.value.trim();
      if (!preview || !previewImg) return;
      if (!value) {
        preview.hidden = true;
        previewImg.removeAttribute("src");
        return;
      }
      previewImg.src = value;
      preview.hidden = false;
    }

    function setCover(path, closeDialog) {
      input.value = path;
      showPreview();
      if (closeDialog && dialog.open) dialog.close();
      input.focus();
    }

    function card(item) {
      var button = document.createElement("button");
      button.type = "button";
      button.className = "cover-item";
      button.title = item.name || "";
      var img = document.createElement("img");
      img.src = item.thumb || item.path;
      img.alt = item.name || "媒体图片";
      img.loading = "lazy";
      var name = document.createElement("span");
      name.textContent = item.name || item.path;
      button.appendChild(img);
      button.appendChild(name);
      button.addEventListener("click", function () {
        setCover(item.path, true);
      });
      return button;
    }

    function load(reset) {
      if (loading) return;
      if (reset) {
        page = 0;
        pages = 0;
        grid.innerHTML = "";
      }
      if (pages && page >= pages) return;
      loading = true;
      setStatus("正在读取媒体库…");
      fetch("/admin/api/media?page=" + (page + 1) + "&per_page=40", {
        credentials: "same-origin"
      }).then(function (response) {
        return response.json().catch(function () { return {}; }).then(function (data) {
          return { ok: response.ok, data: data };
        });
      }).then(function (result) {
        if (!result.ok) throw new Error(result.data.error || "读取媒体库失败");
        var data = result.data;
        page = data.page || page + 1;
        pages = data.totalPages || 0;
        (data.items || []).forEach(function (item) {
          grid.appendChild(card(item));
        });
        if (more) more.hidden = !pages || page >= pages;
        if (!grid.children.length) {
          setStatus("媒体库还没有图片，先上传一张。");
        } else {
          setStatus(data.total ? "共 " + data.total + " 张图片" : "");
        }
      }).catch(function (error) {
        setStatus(error.message || "读取媒体库失败");
      }).then(function () {
        loading = false;
      });
    }

    input.addEventListener("input", showPreview);
    showPreview();

    pick.addEventListener("click", function () {
      if (dialog.open) return;
      dialog.showModal();
      load(true);
    });

    if (more) {
      more.addEventListener("click", function () {
        load(false);
      });
    }

    var close = document.getElementById("cover-dialog-close");
    if (close) close.addEventListener("click", function () { dialog.close(); });

    if (clear) {
      clear.addEventListener("click", function () {
        setCover("", false);
      });
    }

    if (upload) {
      upload.addEventListener("change", function () {
        var file = upload.files && upload.files[0];
        if (!file) return;
        var payload = new FormData();
        payload.append("image", file);
        setStatus("正在上传 " + file.name + "…");
        fetch("/admin/api/media", {
          method: "POST",
          body: payload,
          credentials: "same-origin",
          headers: { "X-CSRF-Token": csrf }
        }).then(function (response) {
          return response.json().catch(function () { return {}; }).then(function (data) {
            return { ok: response.ok, data: data };
          });
        }).then(function (result) {
          if (!result.ok || !result.data.success) {
            throw new Error(result.data.error || "上传失败");
          }
          setCover(result.data.file.url, true);
          setStatus("已选择新上传的图片");
        }).catch(function (error) {
          setStatus(error.message || "上传失败");
        }).then(function () {
          upload.value = "";
        });
      });
    }
  }

  if (formatSelect) {
    formatSelect.addEventListener("change", function () {
      applyMode(formatSelect.value);
    });
  }

  form.addEventListener("submit", sync);
  setupCoverPicker();
  applyMode(formatSelect ? formatSelect.value : "markdown");
})();
