import { routeName } from "/assets/route-name.js";
export const points = ["Depot", "Creek crossing", "Lookout"];
await Promise.resolve();
export const label = routeName(points);
export const summary = label + ": " + points.join(" → ");
