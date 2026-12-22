"use strict";

const themeForm = document.querySelector(".theme-form");
if (themeForm) {
  themeForm.querySelector("select").addEventListener("change", () => {
    themeForm.requestSubmit();
  });
}

for (const select of document.querySelectorAll(".board-status-form select")) {
  select.addEventListener("change", () => select.form.requestSubmit());
}

let draggedCard = null;
for (const card of document.querySelectorAll('.board-card[draggable="true"]')) {
  card.addEventListener("dragstart", () => {
    draggedCard = card;
    card.classList.add("is-dragging");
  });
  card.addEventListener("dragend", () => {
    card.classList.remove("is-dragging");
    draggedCard = null;
  });
}
for (const column of document.querySelectorAll(".board-column")) {
  column.addEventListener("dragover", event => {
    if (draggedCard) event.preventDefault();
  });
  column.addEventListener("drop", event => {
    event.preventDefault();
    if (!draggedCard) return;
    const status = column.dataset.status;
    if (status !== "" && status !== "open" && status !== "in-progress" && status !== "done") return;
    const select = draggedCard.querySelector(".board-status-form select");
    if (select.value === status) return;
    select.value = status;
    select.form.requestSubmit();
  });
}

const timer = document.querySelector(".timer-duration");
if (timer) {
  const initial = Number(timer.dataset.timerElapsed);
  if (!Number.isSafeInteger(initial) || initial < 0) {
    console.error("Invalid timer duration.");
  } else {
    const began = performance.now();
    setInterval(() => {
      const seconds = initial + Math.floor((performance.now() - began) / 1000);
      timer.textContent = [
        Math.floor(seconds / 3600),
        Math.floor(seconds / 60) % 60,
        seconds % 60
      ].map(value => String(value).padStart(2, "0")).join(":");
    }, 1000);
  }
}
