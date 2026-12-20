"use strict";

const themeForm = document.querySelector(".theme-form");
if (themeForm) {
  themeForm.querySelector("select").addEventListener("change", () => {
    themeForm.requestSubmit();
  });
}
