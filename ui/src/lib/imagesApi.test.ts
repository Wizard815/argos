import { describe, expect, it } from "vitest";
import { addPreset, changedVars, extraVars, thumbURL, usesSize, varLabel, workflowLabel, zipURL, type GalleryEntry, type ImageWorkflow } from "./imagesApi";

const pixel: ImageWorkflow = {
  id: "img-pixel",
  argos_model: "comfyui",
  kind: "image",
  defaults: { checkpoint: "sd.safetensors", steps: 25, downscale: 0.125, negative: "blurry", style: "pixel art" },
  vars: ["checkpoint", "downscale", "height", "negative", "prompt", "seed", "steps", "style", "width"],
  needs_image: false,
  uses_prompt: true,
};

describe("imagesApi", () => {
  it("leaves fields with their own input out of More settings", () => {
    expect(extraVars(pixel)).toEqual(["checkpoint", "downscale", "steps", "style"]);
  });

  it("sends only changed settings, in the default's type", () => {
    expect(changedVars(pixel, { checkpoint: "sd.safetensors", steps: "30", downscale: "0.125", style: "" })).toEqual({ steps: 30 });
    expect(changedVars(pixel, { style: "16-bit", steps: "abc" })).toEqual({ style: "16-bit" });
  });

  it("labels and size", () => {
    expect(varLabel("mesh_steps")).toBe("Mesh steps");
    expect(usesSize(pixel)).toBe(true);
    expect(usesSize({ ...pixel, vars: ["image", "seed"] })).toBe(false);
  });

  it("shows a mesh by the picture it came from", () => {
    const e = { id: "20261212-010203-abcd1234", kind: "mesh", preview: "x-preview.png" } as GalleryEntry;
    expect(thumbURL(e)).toBe("/api/images/20261212-010203-abcd1234/preview");
    expect(thumbURL({ ...e, preview: undefined })).toBeNull();
    expect(thumbURL({ ...e, kind: "image" })).toBe("/api/images/20261212-010203-abcd1234/file");
  });
});

describe("entryName", () => {
  it("uses the title, else says what it is", async () => {
    const { entryName } = await import("./imagesApi");
    expect(entryName({ title: "Red soldier", kind: "image" } as GalleryEntry)).toBe("Red soldier");
    expect(entryName({ kind: "mesh" } as GalleryEntry)).toBe("3D model");
  });
});

describe("presets and labels", () => {
  it("adds a preset once, with a comma", () => {
    expect(addPreset("", "plain white background")).toBe("plain white background");
    expect(addPreset("a dwarf,", "plain white background")).toBe("a dwarf, plain white background");
    expect(addPreset("a dwarf, Plain white background", "plain white background")).toBe("a dwarf, Plain white background");
  });

  it("shows plain workflow names and falls back to the id", () => {
    const list = [{ id: "img-pixel", label: "Pixel art" }, { id: "x" }] as ImageWorkflow[];
    expect(workflowLabel(list, "img-pixel")).toBe("Pixel art");
    expect(workflowLabel(list, "x")).toBe("x");
    expect(workflowLabel(list, "gone")).toBe("gone");
    expect(workflowLabel(list, "upload")).toBe("Your picture");
  });

  it("builds a zip link for several entries", () => {
    expect(zipURL(["a", "b"])).toBe("/api/images/zip?ids=a,b");
  });
});
