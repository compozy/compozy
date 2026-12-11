const pages = require("./pages.json");
const query = process.argv.slice(2).join(" ").trim().toLowerCase();

for (const page of pages) {
  const words = page.title.toLowerCase().split(/\s+/);
  if (query && words.some(word => word === query)) {
    console.log(page.title);
  }
}
