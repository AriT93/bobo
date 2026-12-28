const menuButton=document.querySelector(".menu-button");
menuButton.addEventListener("click",()=>{const open=menuButton.getAttribute("aria-expanded")==="true";menuButton.setAttribute("aria-expanded",String(!open));document.querySelector("#primary-menu").classList.toggle("open",!open)});
const copy=document.querySelector("#extra-copy");
document.querySelector("#more").addEventListener("click",event=>{copy.classList.add("open");event.currentTarget.setAttribute("aria-expanded","true");event.currentTarget.hidden=true});
const lazy=new IntersectionObserver(entries=>{for(const entry of entries){if(entry.isIntersecting){const image=entry.target;image.src=image.dataset.src;image.removeAttribute("data-src");lazy.unobserve(image)}}});
for(const image of document.querySelectorAll("img[data-src]"))lazy.observe(image);
