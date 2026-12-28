import { points } from "/assets/route.js";
export function routeName(items = points) {
  return "North loop (" + items.length + " stops)";
}
