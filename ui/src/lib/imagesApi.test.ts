import { describe, expect, it } from "vitest";
import { changedVars, extraVars, thumbURL, usesSize, varLabel, type GalleryEntry, type ImageWorkflow } from "./imagesApi";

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
