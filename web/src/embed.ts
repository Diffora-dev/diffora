export const embed = (page: string, json: string): string => page.replace("__DIFFORA_DATA__", () => json.replace(/</g, "\\u003c"));
