// text-logic.js: small pure text helpers shared by the logic modules. No DOM and no imports.

// fold: lowercase, no diacritics ("sterge" finds "Șterge")
export const fold = (s) => String(s || "").normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
