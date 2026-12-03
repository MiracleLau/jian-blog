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
