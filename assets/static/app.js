// What the pages do beyond links. Every page is complete without this file:
// it marks the section being read and keeps the front page's blocks in place.

/** Marks the section being read, the last whose heading passed under the
 *  bar, where the sections form one column, and scrolls to a section without a step in the browser's history. */
function followSections(toc) {
  const chips = [...toc.querySelectorAll('a[href^="#section-"]')];
  const sections = chips.map((chip) => document.querySelector(chip.hash));
  const fixed = toc.querySelector(".toc-fixed")?.offsetWidth ?? 0;
  let shown = -1;
  const update = () => {
    const column = sections.every((s) => s.offsetLeft === sections[0].offsetLeft);
    const current = column ? sections.filter((s) => s.getBoundingClientRect().top < 80).length - 1 : -1;
    if (current === shown) return;
    shown = current;
    chips.forEach((chip, i) => chip.setAttribute("aria-current", i === current));
    // Where the bar is one row to swipe, the marked chip stays in sight.
    const chip = chips[current] ?? chips[0];
    toc.scrollTo({ left: chip.offsetLeft - (toc.clientWidth + fixed - chip.offsetWidth) / 2 });
  };
  update();
  addEventListener("scroll", update, { passive: true });
  toc.addEventListener("click", (e) => {
    const chip = e.target.closest('a[href^="#"]');
    if (!chip) return;
    e.preventDefault();
    if (chips.includes(chip)) sections[chips.indexOf(chip)].scrollIntoView();
    else scrollTo(0, 0);
  });
}

/** The keyboard reaches the stories a block has no room for, and the browser
 *  then moves the block to show them; leaving moves it back. */
function restoreBlock(list) {
  list.addEventListener("focusout", (e) => { if (!list.contains(e.relatedTarget)) list.scrollLeft = 0; });
}

document.querySelectorAll(".toc").forEach(followSections);
document.querySelectorAll(".titles").forEach(restoreBlock);
