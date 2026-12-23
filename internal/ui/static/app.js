// Comportamentos da interface que o htmx não cobre. Nada de JavaScript
// inline nas páginas: a CSP só permite scripts servidos pelo app.
"use strict";

(function () {
  // Barras de progresso: a largura vem em data-width, porque a CSP bloqueia
  // o atributo style; definir pelo CSSOM é permitido.
  function applyProgress(root) {
    root.querySelectorAll(".progress-bar[data-width]").forEach(function (bar) {
      bar.style.width = Math.min(100, parseFloat(bar.dataset.width) || 0) + "%";
    });
  }

  // "Escolher…": pede ao app o seletor de pasta nativo e preenche o campo.
  function pickFolder(button) {
    var input = document.querySelector(button.dataset.pickFolder);
    if (!input) return;
    button.disabled = true;
    fetch("/dialog/folder", {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: "initial=" + encodeURIComponent(input.value)
    })
      .then(function (response) { return response.json(); })
      .then(function (data) {
        if (data.path) {
          input.value = data.path;
          input.dispatchEvent(new Event("change", { bubbles: true }));
        } else if (data.error) {
          alert(data.error);
        }
      })
      .finally(function () { button.disabled = false; });
  }

  document.addEventListener("click", function (event) {
    var picker = event.target.closest("[data-pick-folder]");
    if (picker) { event.preventDefault(); pickFolder(picker); return; }
    // Um clique fora fecha o menu aberto de uma linha da biblioteca.
    document.querySelectorAll("details.menu[open]").forEach(function (menu) {
      if (!menu.contains(event.target)) menu.open = false;
    });
    var dismiss = event.target.closest("[data-dismiss]");
    if (dismiss) { dismiss.closest(".flash").remove(); return; }
    var fill = event.target.closest("[data-fill]");
    if (fill) {
      var target = document.querySelector(fill.dataset.fill);
      if (target) { target.value = fill.dataset.value; target.focus(); }
    }
  });

  document.addEventListener("change", function (event) {
    // Predefinição salva: preenche o formulário com os valores dela.
    if (event.target.matches("[data-apply-preset]")) applyUserPreset(event.target);
  });

  function applyUserPreset(select) {
    var option = select.selectedOptions[0];
    if (!option || !option.dataset.preset) return;
    var form = select.form;
    var data = JSON.parse(option.dataset.preset);
    form.querySelector("[name=preset]").value = data.preset || "best_video";
    form.querySelector("[name=extra_args]").value = data.extra_args || "";
    var options = data.options || {};
    Object.keys(options).forEach(function (key) {
      var field = form.querySelector("[name='opt." + key + "']");
      if (!field) return;
      if (field.type === "checkbox") field.checked = !!options[key];
      else field.value = options[key] == null ? "" : options[key];
    });
  }

  document.addEventListener("DOMContentLoaded", function () {
    applyProgress(document);
    // O Início leva a trechos recolhidos, como os dias que faltam.
    var linked = location.hash && document.getElementById(location.hash.slice(1));
    if (linked && linked.tagName === "DETAILS") { linked.open = true; linked.scrollIntoView(); }
  });
  document.addEventListener("htmx:afterSwap", function (event) {
    applyProgress(event.target);
  });
  // Pedido enfileirado: limpa os links para o próximo lote.
  document.body.addEventListener("download-queued", function () {
    var urls = document.getElementById("urls");
    if (urls) urls.value = "";
    var inspect = document.getElementById("inspect-result");
    if (inspect) inspect.innerHTML = "";
  });

  // Erro de rede numa ação do htmx: avisa em vez de ficar calado.
  document.addEventListener("htmx:sendError", function () {
    var flash = document.getElementById("flash");
    if (flash) flash.innerHTML = '<div class="flash flash-error" role="alert"><span>O Acervo não respondeu. Ele ainda está aberto?</span></div>';
  });
})();
