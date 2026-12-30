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

  function prepareAnchor() {
    var query = document.getElementById("anchor-query");
    if (!query || query.dataset.ready) return;
    query.dataset.ready = "1";
    var form = query.form;
    var list = form.querySelector(".anchor-list");
    var status = form.querySelector("#anchor-status");
    var button = form.querySelector("button");
    var before = form.elements.namedItem("before");
    function normalize(text) {
      return text.normalize("NFD").toLowerCase().replace(/[\u0300-\u036f]/g, "")
        .replace(/[^a-z0-9]+/g, " ").trim();
    }
    var rows = Array.from(list.children).map(function (node) {
      var radio = node.querySelector("input");
      return {node: node, radio: radio, title: radio ? normalize(node.textContent) : ""};
    });
    function filter() {
      var words = normalize(query.value).split(" ");
      var matches = 0;
      rows.forEach(function (row) {
        row.node.hidden = !words.every(function (word) { return row.title.includes(word); });
        if (row.radio) {
          row.radio.checked = false;
          if (!row.node.hidden) matches++;
        }
      });
      before.value = "";
      button.disabled = true;
      list.scrollTop = 0;
      status.textContent = matches ? "Escolha uma homilia. Opções encontradas: " + matches + "." :
        "Nenhuma homilia encontrada. Tente outra palavra ou confira a playlist.";
    }
    query.addEventListener("input", filter);
    form.addEventListener("submit", function (event) {
      var n = Number(before.value);
      if (n > Number(status.dataset.limit) && !window.confirm(
        "Há " + n + " entradas mais recentes. Confirma que esta é a homilia do arquivo e que deseja recuperar as próximas em lotes?"
      )) {
        event.preventDefault();
        event.stopImmediatePropagation();
      }
    }, true);
    list.addEventListener("change", function (event) {
      var choice = event.target;
      before.value = choice.dataset.before;
      var n = Number(before.value), limit = Number(status.dataset.limit);
      status.textContent = n === 0 ? "Este é o vídeo mais recente. Nenhum vídeo novo será baixado." :
        "Vídeos mais recentes na playlist: " + n + ". " +
        (n > limit ? "Sincronize em lotes de até " + limit + " até concluir." : "Só serão baixados os que faltam.");
      button.disabled = false;
    });
    filter();
  }

  document.addEventListener("DOMContentLoaded", function () {
    prepareAnchor();
    applyProgress(document);
    // O Início leva a trechos recolhidos, como os dias que faltam.
    var linked = location.hash && document.getElementById(location.hash.slice(1));
    if (linked && linked.tagName === "DETAILS") { linked.open = true; linked.scrollIntoView(); }
  });
  document.addEventListener("htmx:afterSwap", function (event) {
    applyProgress(event.target);
    prepareAnchor();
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
