import test from "node:test";
import assert from "node:assert/strict";
import { mergeProjects } from "./projects.js";

const local = [
  { name: "drone", path: "code/drone", github: "Me/Drone", remote: "github.com/Me/Drone", languages: [{ name: "C", files: 3 }], branch: "main" },
  { name: "scratch", path: "scratch", github: "", remote: "", languages: [], branch: "" },
];
const repos = [
  { name: "drone", fullName: "me/drone", description: "flight code", language: "C", stars: 4, pushed: "2026-01-01T00:00:00Z", url: "https://github.com/me/drone" },
  { name: "site", fullName: "me/site", description: "", language: "", stars: 0, pushed: "2025-01-01T00:00:00Z", url: "https://github.com/me/site" },
];

test("a repository with a local copy links to its folder, case-insensitively", () => {
  const [drone] = mergeProjects(local, repos);
  assert.equal(drone.state, "on disk");
  assert.equal(drone.folder, "code/drone");
});

test("a repository without a copy is marked not cloned", () => {
  const site = mergeProjects(local, repos).find((c) => c.title === "site");
  assert.equal(site.state, "not cloned");
  assert.equal(site.folder, null);
});

test("local projects with no matching repository are still listed, once", () => {
  const cards = mergeProjects(local, repos);
  assert.equal(cards.filter((c) => c.title === "drone").length, 1);
  const scratch = cards.find((c) => c.title === "scratch");
  assert.equal(scratch.state, "local only");
  assert.equal(scratch.text, "no remote");
});

test("works with nothing at all", () => {
  assert.deepEqual(mergeProjects([], []), []);
});
