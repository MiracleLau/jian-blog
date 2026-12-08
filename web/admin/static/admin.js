(function () {
  "use strict";

  document.addEventListener("click", function (event) {
    var confirmButton = event.target.closest("[data-confirm]");
    if (confirmButton && !window.confirm(confirmButton.getAttribute("data-confirm"))) {
      event.preventDefault();
      return;
    }

    var copyButton = event.target.closest("[data-copy]");
    if (!copyButton) return;
    var value = copyButton.getAttribute("data-copy");
    var done = function () {
      var label = copyButton.textContent;
      copyButton.textContent = "已复制";
      window.setTimeout(function () {
        copyButton.textContent = label;
      }, 1500);
    };
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(value).then(done, function () {
        window.prompt("复制这个地址：", value);
      });
      return;
    }
    var field = document.createElement("textarea");
    field.value = value;
    field.setAttribute("readonly", "");
    field.style.position = "fixed";
    field.style.opacity = "0";
    document.body.appendChild(field);
    field.select();
    try {
      document.execCommand("copy");
      done();
    } catch (error) {
      window.prompt("复制这个地址：", value);
    }
    document.body.removeChild(field);
  });
})();

(function () {
  "use strict";

  var installForm = document.getElementById("theme-install");
  if (!installForm) return;
  installForm.addEventListener("submit", function (event) {
    event.preventDefault();
    var meta = document.querySelector('meta[name="csrf-token"]');
    var csrf = meta ? meta.getAttribute("content") : "";
    fetch(installForm.action, {
      method: "POST",
      headers: { "X-CSRF-Token": csrf },
      body: new FormData(installForm)
    }).then(function (response) {
      window.location.href = response.redirected ? response.url : "/admin/theme";
    }, function () {
      window.location.href = "/admin/theme?notice=" + encodeURIComponent("上传失败，请重试。");
    });
  });
})();

(function () {
  "use strict";

  var form = document.getElementById("media-upload");
  if (!form) return;
  var status = document.getElementById("media-upload-status");
  var button = form.querySelector('button[type="submit"]');

  form.addEventListener("submit", function (event) {
    event.preventDefault();
    var meta = document.querySelector('meta[name="csrf-token"]');
    var csrf = meta ? meta.getAttribute("content") : "";
    button.disabled = true;
    if (status) status.textContent = "上传中…";

    fetch(form.action, {
      method: "POST",
      headers: { "X-CSRF-Token": csrf },
      body: new FormData(form)
    }).then(function (response) {
      return response.json().then(function (data) {
        if (!response.ok || !data.success) {
          throw new Error((data && data.error) || "上传失败");
        }
        var name = data.file && data.file.name ? data.file.name : "图片";
        window.location.href = "/admin/media?notice=" + encodeURIComponent("已上传 " + name + "。");
      });
    }).then(null, function (error) {
      button.disabled = false;
      if (status) status.textContent = error.message || "上传失败，请重试。";
    });
  });
})();

(function () {
  "use strict";

  var form = document.getElementById("menu-form");
  if (!form) return;

  function rows(list) {
    return Array.prototype.filter.call(list.children, function (el) {
      return el.classList && el.classList.contains("menu-row");
    });
  }

  function setDepth(row, depth) {
    row.dataset.depth = String(depth);
    row.style.setProperty("--depth", depth);
    var input = row.querySelector('input[name$="_depth"]');
    if (input) input.value = String(depth);
  }

  function sync(list) {
    var previous = 0;
    rows(list).forEach(function (row, index) {
      var depth = parseInt(row.dataset.depth, 10) || 0;
      var max = index === 0 ? 0 : previous + 1;
      if (depth < 0) depth = 0;
      if (depth > max) depth = max;
      if (index === 0) depth = 0;
      setDepth(row, depth);
      previous = depth;
    });
    var empty = list.parentNode.querySelector(".menu-empty");
    if (empty) empty.hidden = rows(list).length > 0;
  }

  function addRow(list, title, url) {
    var key = list.dataset.menu;
    var row = document.createElement("li");
    row.className = "menu-row";
    row.dataset.depth = "0";
    row.style.setProperty("--depth", 0);
    row.innerHTML =
      '<button type="button" class="drag-handle" draggable="true" aria-label="拖动排序，或用上下方向键移动" title="拖动排序">⠿</button>' +
      '<input type="text" name="' + key + '_title" placeholder="标题" aria-label="菜单标题" required>' +
      '<input type="text" name="' + key + '_url" placeholder="/path 或 https://…" aria-label="菜单链接" required>' +
      '<input type="hidden" name="' + key + '_depth" value="0">' +
      '<div class="row-tools">' +
      '<button type="button" data-indent="-1" aria-label="提升一级" title="提升一级">←</button>' +
      '<button type="button" data-indent="1" aria-label="降为子菜单" title="降为子菜单">→</button>' +
      '<button type="button" data-remove aria-label="删除这一项" title="删除">×</button>' +
      "</div>";
    if (title) row.querySelector('input[name$="_title"]').value = title;
    if (url) row.querySelector('input[name$="_url"]').value = url;
    list.appendChild(row);
    sync(list);
    row.querySelector('input[name$="_title"]').focus();
  }

  form.addEventListener("change", function (event) {
    var select = event.target.closest("[data-quick-add]");
    if (!select) return;
    var option = select.selectedOptions[0];
    if (!option || !option.value) return;
    var list = form.querySelector('.menu-list[data-menu="' + select.dataset.quickAdd + '"]');
    if (list) addRow(list, option.dataset.title, option.dataset.url);
    select.selectedIndex = 0;
  });

  form.addEventListener("click", function (event) {
    var add = event.target.closest("[data-add-menu]");
    if (add) {
      var target = form.querySelector('.menu-list[data-menu="' + add.getAttribute("data-add-menu") + '"]');
      if (target) addRow(target);
      return;
    }
    var row = event.target.closest(".menu-row");
    if (!row) return;
    var indent = event.target.closest("[data-indent]");
    if (indent) {
      var depth = parseInt(row.dataset.depth, 10) || 0;
      row.dataset.depth = String(depth + parseInt(indent.getAttribute("data-indent"), 10));
      sync(row.parentNode);
      return;
    }
    if (event.target.closest("[data-remove]")) {
      var list = row.parentNode;
      row.remove();
      sync(list);
    }
  });

  var dragged = null;

  form.querySelectorAll(".menu-list").forEach(function (list) {
    list.addEventListener("dragstart", function (event) {
      var handle = event.target.closest(".drag-handle");
      if (!handle) {
        event.preventDefault();
        return;
      }
      dragged = handle.closest(".menu-row");
      if (!dragged) {
        event.preventDefault();
        return;
      }
      dragged.classList.add("dragging");
      event.dataTransfer.effectAllowed = "move";
      event.dataTransfer.setData("text/plain", "menu");
    });

    list.addEventListener("dragover", function (event) {
      if (!dragged || dragged.parentNode !== list) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = "move";
      var target = event.target.closest(".menu-row");
      if (!target || target === dragged) return;
      var rect = target.getBoundingClientRect();
      var after = event.clientY > rect.top + rect.height / 2;
      list.insertBefore(dragged, after ? target.nextSibling : target);
    });

    list.addEventListener("drop", function (event) {
      event.preventDefault();
    });

    list.addEventListener("dragend", function () {
      if (!dragged) return;
      dragged.classList.remove("dragging");
      dragged = null;
      sync(list);
    });

    sync(list);
  });

  form.addEventListener("keydown", function (event) {
    var handle = event.target.closest(".drag-handle");
    if (!handle) return;
    var row = handle.closest(".menu-row");
    var list = row.parentNode;
    if (event.key === "ArrowUp" && row.previousElementSibling) {
      list.insertBefore(row, row.previousElementSibling);
      sync(list);
      event.preventDefault();
      handle.focus();
    } else if (event.key === "ArrowDown" && row.nextElementSibling) {
      list.insertBefore(row, row.nextElementSibling.nextSibling);
      sync(list);
      event.preventDefault();
      handle.focus();
    } else if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
      var depth = parseInt(row.dataset.depth, 10) || 0;
      row.dataset.depth = String(depth + (event.key === "ArrowRight" ? 1 : -1));
      sync(list);
      event.preventDefault();
      handle.focus();
    }
  });
})();
