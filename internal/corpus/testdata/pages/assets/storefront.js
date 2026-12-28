const inventory = [
  {id:"trail-pack",name:"Trail Pack",category:"bags",price:128,stock:8,badge:"Bestseller",description:"A weather-ready day pack with a removable tool roll."},
  {id:"canvas-roll",name:"Canvas Tool Roll",category:"tools",price:42,stock:0,badge:"Small batch",description:"Waxed canvas pockets keep the essentials close."},
  {id:"camp-mug",name:"Camp Mug",category:"tools",price:24,stock:24,badge:"",description:"A double-wall steel cup for slow mornings outside."},
  {id:"market-tote",name:"Market Tote",category:"bags",price:36,stock:12,badge:"Repairable",description:"A sturdy carryall sewn from reclaimed sailcloth."}
];
const catalog = document.querySelector("#products");
const template = document.querySelector("#product-template");
const category = document.querySelector("#category");
const sort = document.querySelector("#sort");
const available = document.querySelector("#available");
const money = new Intl.NumberFormat("en-US", {style:"currency",currency:"USD"});
let basket = 0;
function paint() {
  const rows = inventory.filter(item => (category.value === "all" || item.category === category.value) && (!available.checked || item.stock > 0));
  if (sort.value === "price-low") rows.sort((a,b) => a.price-b.price);
  if (sort.value === "price-high") rows.sort((a,b) => b.price-a.price);
  catalog.replaceChildren();
  for (const item of rows) {
    const card = template.content.firstElementChild.cloneNode(true);
    card.dataset.product = item.id;
    card.querySelector(".product-category").textContent = item.category;
    card.querySelector("h3").textContent = item.name;
    card.querySelector(".description").textContent = item.description;
    card.querySelector(".price").textContent = money.format(item.price);
    card.querySelector(".badge").dataset.badge = item.badge;
    card.querySelector("button").disabled = item.stock === 0;
    card.querySelector("button").addEventListener("click", () => { basket++; document.querySelector("#basket-count").textContent = basket; });
    catalog.append(card);
  }
  document.querySelector("#result-count").textContent = `${rows.length} items`;
}
function fromAddress() {
  const query = new URLSearchParams(location.search);
  if (["bags","tools"].includes(query.get("category"))) category.value = query.get("category");
  if (["price-low","price-high"].includes(query.get("sort"))) sort.value = query.get("sort");
  available.checked = query.get("stock") === "yes";
  paint();
}
for (const control of [category, sort, available]) control.addEventListener("change", paint);
fetch("/assets/products.json").then(response => response.json()).then(data => { inventory.splice(0,inventory.length,...data); fromAddress(); });
