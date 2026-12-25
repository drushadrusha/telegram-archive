(() => {
  "use strict";

  const sections = Array.from(document.querySelectorAll(".doc-section"));
  const sectionLinks = Array.from(
    document.querySelectorAll('.toc ol a[href^="#"], .toc-mobile a[href^="#"]'),
  );

  let activeSection = "";

  function setActiveSection(id) {
    sectionLinks.forEach((link) => {
      const isActive = link.hash === `#${id}`;
      link.classList.toggle("is-active", isActive);
      if (isActive) {
        link.setAttribute("aria-current", "location");
      } else {
        link.removeAttribute("aria-current");
      }
    });
  }

  function updateActiveSection() {
    if (sections.length === 0) return;

    const mark = 120;
    let current = sections[0].id;

    for (const section of sections) {
      if (section.getBoundingClientRect().top <= mark) current = section.id;
    }

    const atBottom =
      window.innerHeight + window.scrollY >=
      document.documentElement.scrollHeight - 4;
    if (atBottom) current = sections[sections.length - 1].id;

    if (current !== activeSection) {
      activeSection = current;
      setActiveSection(current);
    }
  }

  let scrollFrame = 0;
  function requestActiveUpdate() {
    if (scrollFrame) return;
    scrollFrame = requestAnimationFrame(() => {
      scrollFrame = 0;
      updateActiveSection();
    });
  }

  window.addEventListener("scroll", requestActiveUpdate, { passive: true });
  window.addEventListener("resize", requestActiveUpdate);
  window.addEventListener("hashchange", () => {
    window.setTimeout(updateActiveSection, 80);
  });
  updateActiveSection();

  async function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch {
        // Fall through to the selection-based fallback.
      }
    }

    const area = document.createElement("textarea");
    area.value = text;
    area.setAttribute("readonly", "");
    area.style.position = "fixed";
    area.style.top = "-1000px";
    area.style.opacity = "0";
    document.body.appendChild(area);
    area.select();

    let copied = false;
    try {
      copied = document.execCommand("copy");
    } catch {
      copied = false;
    }
    area.remove();
    return copied;
  }

  const copyStatus = document.getElementById("copy-status");
  const copyTimers = new WeakMap();
  const isRu = document.documentElement.lang.toLowerCase().startsWith("ru");
  const copyStrings = isRu
    ? {
        copy: "Копировать",
        copied: "Скопировано",
        failed: "Ошибка",
        sample: (i) => `пример кода ${i}`,
        ariaCopy: (l) => `Копировать: ${l}`,
        ariaCopied: (l) => `Скопировано: ${l}`,
        ariaFailed: (l) => `Не удалось скопировать: ${l}`,
        statusCopied: (l) => `${l} скопирован в буфер обмена.`,
        statusFailed:
          "Не удалось скопировать. Выделите текст и скопируйте вручную.",
      }
    : {
        copy: "Copy",
        copied: "Copied",
        failed: "Copy failed",
        sample: (i) => `code sample ${i}`,
        ariaCopy: (l) => `Copy ${l}`,
        ariaCopied: (l) => `Copied ${l}`,
        ariaFailed: (l) => `Copy ${l} failed`,
        statusCopied: (l) => `${l} copied to clipboard.`,
        statusFailed:
          "Could not copy. Select the text and copy it manually.",
      };

  document.querySelectorAll(".code-block").forEach((block, index) => {
    const code = block.querySelector("code");
    const codeTop = block.querySelector(".code-top");
    if (!code || !codeTop) return;

    const label =
      block.querySelector(".code-label")?.textContent.trim() ||
      copyStrings.sample(index + 1);
    const button = document.createElement("button");
    button.type = "button";
    button.className = "copy-button";
    button.textContent = copyStrings.copy;
    button.setAttribute("aria-label", copyStrings.ariaCopy(label));

    button.addEventListener("click", async () => {
      const copied = await copyText(code.textContent.replace(/\n$/, ""));

      if (copied) {
        button.textContent = copyStrings.copied;
        button.dataset.state = "copied";
        button.setAttribute("aria-label", copyStrings.ariaCopied(label));
        if (copyStatus) {
          copyStatus.textContent = copyStrings.statusCopied(label);
        }
      } else {
        button.textContent = copyStrings.failed;
        button.dataset.state = "failed";
        button.setAttribute("aria-label", copyStrings.ariaFailed(label));
        if (copyStatus) {
          copyStatus.textContent = copyStrings.statusFailed;
        }
      }

      window.clearTimeout(copyTimers.get(button));
      copyTimers.set(
        button,
        window.setTimeout(() => {
          button.textContent = copyStrings.copy;
          button.setAttribute("aria-label", copyStrings.ariaCopy(label));
          delete button.dataset.state;
          if (copyStatus) copyStatus.textContent = "";
        }, 2300),
      );
    });

    codeTop.appendChild(button);
  });

  document.querySelectorAll(".toc-mobile").forEach((toc) => {
    toc.querySelectorAll('a[href^="#"]').forEach((link) => {
      link.addEventListener("click", () => {
        toc.open = false;
      });
    });
  });
})();
