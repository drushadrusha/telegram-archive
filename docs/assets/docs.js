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

  document.querySelectorAll(".code-block").forEach((block, index) => {
    const code = block.querySelector("code");
    const codeTop = block.querySelector(".code-top");
    if (!code || !codeTop) return;

    const label =
      block.querySelector(".code-label")?.textContent.trim() ||
      `code sample ${index + 1}`;
    const button = document.createElement("button");
    button.type = "button";
    button.className = "copy-button";
    button.textContent = "Copy";
    button.setAttribute("aria-label", `Copy ${label}`);

    button.addEventListener("click", async () => {
      const copied = await copyText(code.textContent.replace(/\n$/, ""));

      if (copied) {
        button.textContent = "Copied";
        button.dataset.state = "copied";
        button.setAttribute("aria-label", `Copied ${label}`);
        if (copyStatus) {
          copyStatus.textContent = `${label} copied to clipboard.`;
        }
      } else {
        button.textContent = "Copy failed";
        button.dataset.state = "failed";
        button.setAttribute("aria-label", `Copy ${label} failed`);
        if (copyStatus) {
          copyStatus.textContent =
            "Could not copy. Select the text and copy it manually.";
        }
      }

      window.clearTimeout(copyTimers.get(button));
      copyTimers.set(
        button,
        window.setTimeout(() => {
          button.textContent = "Copy";
          button.setAttribute("aria-label", `Copy ${label}`);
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
