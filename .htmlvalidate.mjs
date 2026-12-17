// html-validate on the rendered pages (make validate): accessibility and
// HTML rules beyond the W3C validator.
export default {
  extends: ["html-validate:recommended"],
  rules: {
    // Lower-case <!doctype html> is valid HTML and our style.
    "doctype-style": "off",
    // Checkbox groups share one name on purpose (e.g. "module", "fuer");
    // ordered lists of fields use "[]" names instead (Schiffe: "start[]").
    "form-dup-name": ["error", { shared: ["radio", "checkbox", "button", "reset", "submit"] }],
  },
};
