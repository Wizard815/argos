"""drawtoasset Blender generator.

Turns a drawing into rigged, coloured 3D models with plain algorithms (no
trained models): the drawing's outline is filled, inflated into a rounded
mesh, coloured by projecting the drawing onto it, and rigged from the
outline's centre lines with Blender's automatic (bone heat) weights.

Run inside Blender:

    blender -b --factory-startup -P generate.py -- job.json

job.json:
    {
      "drawing": "/abs/drawing.png",
      "out": "/abs/out",
      "render": {"size": 320, "engine": "WORKBENCH"},
      "exports": ["glb"],              # add "blend" for a .blend file
      "variants": [{"id": "v1", "params": {...}}, ...]
    }

Each variant writes out/<id>/model.glb, front.png, back.png and info.json.
A line "DTA-PROGRESS <done>/<total>" goes to stdout after each variant.
"""

import colorsys
import json
import math
import os
import sys
import time
import traceback
from collections import deque

import bpy
import bmesh
import numpy as np
from mathutils import Vector

DEFAULTS = {
    # shape
    "detail": 120,        # working grid size in pixels (longest side)
    "inflate": 0.9,       # depth vs. a round tube (1 = round)
    "puff": 0.8,          # <1 flatter tops, 1 round
    "back_depth": 0.9,    # back side depth vs. front
    "height_smooth": 3,   # blur passes on the height map
    "mesh_smooth": 2,     # smoothing passes on the mesh
    "lowpoly": 0.0,       # 0 smooth .. 1 very low poly
    "flat_shading": 0,    # 1 = faceted look
    "width": 1.0,         # stretch sideways
    "top_scale": 1.0,     # >1 grows the upper part (big heads)
    "threshold": 0.25,    # how different from the paper a pixel must be
    # colour
    "color_mode": 1,      # 0 drawn, 1 fill blank areas, 2 recolour all
    "hue": 0.3,
    "hue_spread": 0.15,
    "saturation": 0.6,
    "value": 0.85,
    "hue_shift": 0.0,     # shifts the drawn colours too
    "color_sat": 1.0,     # saturation multiplier for drawn colours
    "posterize": 0,       # 0 off, else levels per channel
    "outline": 1.0,       # 0 hides lines, 1 as drawn, 2 bolder
    "back_style": 1,      # 0 mirror the front, 1 plain back (no lines)
    "roughness": 0.7,
    # rig
    "rig": 1,
    "bone_len": 18,       # pixels per bone on the working grid
    "prune": 6,           # drop centre-line twigs shorter than this
    # added later (only append: the taste model's vector order)
    "parts": 0.7,         # 0 one balloon, 1 each drawn part bulges alone
}

MODEL_HEIGHT = 2.0  # metres, feet at z = 0
LINE_LUMA = 0.35


# ---------------------------------------------------------------- image ops

def load_rgba(path, maxdim):
    """Load an image as float RGBA, top row first, longest side <= maxdim."""
    img = bpy.data.images.load(path, check_existing=False)
    w, h = img.size
    scale = min(1.0, maxdim / float(max(w, h)))
    if scale < 1.0:
        img.scale(max(1, int(round(w * scale))), max(1, int(round(h * scale))))
        w, h = img.size
    px = np.empty(w * h * 4, dtype=np.float32)
    img.pixels.foreach_get(px)
    bpy.data.images.remove(img)
    return px.reshape(h, w, 4)[::-1].copy()


def shift(a, dy, dx, fill):
    out = np.full_like(a, fill)
    h, w = a.shape[:2]
    ys = slice(max(dy, 0), h + min(dy, 0))
    yd = slice(max(-dy, 0), h + min(-dy, 0))
    xs = slice(max(dx, 0), w + min(dx, 0))
    xd = slice(max(-dx, 0), w + min(-dx, 0))
    out[ys, xs] = a[yd, xd]
    return out


N8 = [(-1, -1), (-1, 0), (-1, 1), (0, -1), (0, 1), (1, -1), (1, 0), (1, 1)]
N4 = [(-1, 0), (1, 0), (0, -1), (0, 1)]


def silhouette(rgba, threshold):
    """Filled outline of the drawing: everything the paper can't reach."""
    h, w = rgba.shape[:2]
    alpha = rgba[..., 3]
    if alpha.min() < 0.5:
        ink = alpha >= 0.5
    else:
        border = np.concatenate([rgba[0, :, :3], rgba[-1, :, :3], rgba[:, 0, :3], rgba[:, -1, :3]])
        paper = np.median(border, axis=0)
        ink = np.abs(rgba[..., :3] - paper).max(axis=2) > threshold
    open_ = ~ink
    outside = np.zeros((h, w), bool)
    outside[0, :] = open_[0, :]
    outside[-1, :] = open_[-1, :]
    outside[:, 0] |= open_[:, 0]
    outside[:, -1] |= open_[:, -1]
    while True:
        grown = outside.copy()
        for dy, dx in N4:
            grown |= shift(outside, dy, dx, False)
        grown &= open_
        if (grown == outside).all():
            break
        outside = grown
    mask = ~outside
    return largest_component(mask)


def label(mask, conn=N8):
    """Connected components; returns (labels, sizes). Label 0 is background."""
    h, w = mask.shape
    lab = np.zeros((h, w), np.int32)
    sizes = [0]
    n = 0
    ys, xs = np.nonzero(mask)
    for y0, x0 in zip(ys.tolist(), xs.tolist()):
        if lab[y0, x0]:
            continue
        n += 1
        lab[y0, x0] = n
        q = deque([(y0, x0)])
        size = 0
        while q:
            y, x = q.popleft()
            size += 1
            for dy, dx in conn:
                yy, xx = y + dy, x + dx
                if 0 <= yy < h and 0 <= xx < w and mask[yy, xx] and not lab[yy, xx]:
                    lab[yy, xx] = n
                    q.append((yy, xx))
        sizes.append(size)
    return lab, np.array(sizes)


def largest_component(mask):
    if not mask.any():
        return mask
    lab, sizes = label(mask, N4)
    sizes[0] = 0
    return lab == int(np.argmax(sizes))


def distance(mask):
    """Approximate Euclidean distance to the outside (alternating 4/8 steps)."""
    d = np.zeros(mask.shape, np.float32)
    cur = mask.copy()
    step = 0
    while cur.any():
        step += 1
        d[cur] = step
        conn = N4 if step % 2 else N8
        er = cur.copy()
        for dy, dx in conn:
            er &= shift(cur, dy, dx, False)
        cur = er
    # scale the octagonal metric closer to Euclidean
    return d * 1.05


def local_radius(d, mask):
    """Radius of the biggest inscribed disc covering each pixel."""
    val = d.copy()
    budget = d.copy()
    for _ in range(int(d.max()) + 1):
        changed = False
        for dy, dx in N8:
            step = 1.414 if dy and dx else 1.0
            nv = shift(val, dy, dx, 0.0)
            nb = shift(budget, dy, dx, 0.0) - step
            better = mask & (nb > 0) & (nv > val)
            if better.any():
                val = np.where(better, nv, val)
                budget = np.where(better, nb, budget)
                changed = True
        if not changed:
            break
    return val


def blur(a, mask, passes):
    a = a.copy()
    for _ in range(int(passes)):
        acc = a.copy()
        cnt = np.ones_like(a)
        for dy, dx in N8:
            m = shift(mask, dy, dx, False).astype(np.float32)
            acc += shift(a, dy, dx, 0.0) * m
            cnt += m
        a = np.where(mask, acc / cnt, 0.0)
    return a


def skeleton(mask):
    """Zhang-Suen thinning."""
    img = mask.copy()
    while True:
        changed = False
        for it in (0, 1):
            p = [shift(img, dy, dx, False) for dy, dx in
                 [(1, 0), (1, -1), (0, -1), (-1, -1), (-1, 0), (-1, 1), (0, 1), (1, 1)]]
            # p2..p9 clockwise from north: north is row-1
            p2, p3, p4, p5, p6, p7, p8, p9 = p
            nb = sum(x.astype(np.int32) for x in p)
            seq = p + [p2]
            trans = sum(((~seq[i]) & seq[i + 1]).astype(np.int32) for i in range(8))
            if it == 0:
                c = ~(p2 & p4 & p6) & ~(p4 & p6 & p8)
            else:
                c = ~(p2 & p4 & p8) & ~(p2 & p6 & p8)
            rm = img & (nb >= 2) & (nb <= 6) & (trans == 1) & c
            if rm.any():
                img &= ~rm
                changed = True
        if not changed:
            return img


# ---------------------------------------------------------------- colour

def rgb_to_hsv(rgb):
    r, g, b = rgb[..., 0], rgb[..., 1], rgb[..., 2]
    mx = rgb.max(-1)
    mn = rgb.min(-1)
    df = mx - mn
    h = np.zeros_like(mx)
    nz = df > 1e-6
    rm = nz & (mx == r)
    gm = nz & (mx == g) & ~rm
    bm = nz & ~rm & ~gm
    h[rm] = ((g - b)[rm] / df[rm]) % 6
    h[gm] = (b - r)[gm] / df[gm] + 2
    h[bm] = (r - g)[bm] / df[bm] + 4
    h = h / 6.0
    s = np.where(mx > 1e-6, df / np.maximum(mx, 1e-6), 0)
    return np.stack([h, s, mx], -1)


def hsv_to_rgb(hsv):
    h, s, v = hsv[..., 0] % 1.0, np.clip(hsv[..., 1], 0, 1), np.clip(hsv[..., 2], 0, 1)
    i = np.floor(h * 6).astype(np.int32) % 6
    f = h * 6 - np.floor(h * 6)
    p, q, t = v * (1 - s), v * (1 - f * s), v * (1 - (1 - f) * s)
    choices = [(v, t, p), (q, v, p), (p, v, t), (p, q, v), (t, p, v), (v, p, q)]
    out = np.zeros(h.shape + (3,), np.float32)
    for k, (a, b, c) in enumerate(choices):
        m = i == k
        out[m] = np.stack([a[m], b[m], c[m]], -1)
    return out


class Drawing:
    """Per-job cache of everything that only depends on the drawing."""

    def __init__(self, path):
        self.path = path
        self.tex = load_rgba(path, 512)
        self.grids = {}
        self.regions = None

    def grid(self, detail, threshold):
        key = (int(detail), round(float(threshold), 3))
        if key not in self.grids:
            rgba = load_rgba(self.path, int(detail))
            mask = silhouette(rgba, threshold)
            d = distance(mask)
            self.grids[key] = (mask, d, local_radius(d, mask))
        return self.grids[key]

    def texture_parts(self, threshold):
        """Line mask, region labels and the texture-size silhouette."""
        if self.regions is None:
            rgb = self.tex[..., :3]
            mask = silhouette(self.tex, threshold)
            luma = rgb @ np.array([0.299, 0.587, 0.114], np.float32)
            lines = mask & (luma < LINE_LUMA)
            lab, sizes = label(mask & ~lines, N4)
            # the outer outline wraps round the model's rim, where it shows
            # as a black seam from the side; colour it like the inside instead
            edge = distance(mask) <= max(4.0, 0.025 * max(mask.shape))
            self.rim_lines = lines & edge
            self.regions = (mask, lines, lab, sizes)
        return self.regions

    def part_grid(self, detail, threshold):
        """Per-part distance and radius on the working grid.

        A part is an area the drawn lines close off (head, body, an arm).
        Line pixels and tiny areas (eyes, dots) join the part next to them.
        Returns (labels, d_part, rad_part) shaped like the grid.
        """
        key = ("parts", int(detail), round(float(threshold), 3))
        if key in self.grids:
            return self.grids[key]
        mask, d, rad = self.grid(detail, threshold)
        tmask, lines, lab, sizes = self.texture_parts(threshold)
        lab = lab.copy()
        total = max(1, int(tmask.sum()))
        small = np.nonzero(sizes < 0.004 * total)[0]
        lab[np.isin(lab, small)] = 0
        # grow parts into lines and tiny areas
        for _ in range(64):
            todo = tmask & (lab == 0)
            if not todo.any():
                break
            for dy, dx in N8:
                nb = shift(lab, dy, dx, 0)
                fill = todo & (nb > 0) & (lab == 0)
                lab[fill] = nb[fill]
        # sample onto the working grid
        gh, gw = mask.shape
        th, tw = lab.shape
        ys = np.minimum(((np.arange(gh) + 0.5) * th / gh).astype(int), th - 1)
        xs = np.minimum(((np.arange(gw) + 0.5) * tw / gw).astype(int), tw - 1)
        glab = lab[ys][:, xs] * mask
        # pixels on the grid silhouette the texture missed take a neighbour
        for _ in range(8):
            todo = mask & (glab == 0)
            if not todo.any():
                break
            for dy, dx in N8:
                nb = shift(glab, dy, dx, 0)
                fill = todo & (nb > 0) & (glab == 0)
                glab[fill] = nb[fill]
        dp = np.zeros_like(d)
        rp = np.zeros_like(rad)
        for k in np.unique(glab):
            if k == 0:
                continue
            m = glab == k
            if m.sum() < 4:
                dp[m], rp[m] = d[m], rad[m]
                continue
            dk = distance(m)
            rk = local_radius(dk, m)
            dp[m], rp[m] = dk[m], rk[m]
        self.grids[key] = (glab, dp, rp)
        return self.grids[key]


def make_texture(dr, p):
    """Front|back atlas as float RGBA, top row first."""
    mask, lines, lab, sizes = dr.texture_parts(p["threshold"])
    rgb = dr.tex[..., :3].copy()
    hsv = rgb_to_hsv(rgb)
    mode = int(round(p["color_mode"]))
    nreg = len(sizes) - 1
    if mode > 0 and nreg > 0:
        order = np.argsort(-sizes[1:]) + 1
        golden = 0.618033988749895
        pal = {}
        for rank, reg in enumerate(order.tolist()):
            hh = p["hue"] + p["hue_spread"] * ((rank * golden) % 1.0 - 0.5) * 2
            vv = p["value"] * (1.0 - 0.12 * ((rank * 0.37) % 1.0))
            pal[reg] = colorsys.hsv_to_rgb(hh % 1.0, p["saturation"], min(1.0, vv))
        reg_sat = np.zeros(nreg + 1)
        reg_val = np.zeros(nreg + 1)
        flat = lab.ravel()
        np.add.at(reg_sat, flat, hsv[..., 1].ravel())
        np.add.at(reg_val, flat, hsv[..., 2].ravel())
        cnt = np.maximum(sizes, 1)
        reg_sat /= cnt
        reg_val /= cnt
        for reg, col in pal.items():
            blank = reg_sat[reg] < 0.12 and reg_val[reg] > 0.75
            if mode == 2 or blank:
                rgb[lab == reg] = col
    # drawn-colour tweaks
    hsv = rgb_to_hsv(rgb)
    hsv[..., 0] += p["hue_shift"]
    hsv[..., 1] *= p["color_sat"]
    rgb = hsv_to_rgb(hsv)
    lv = int(round(p["posterize"]))
    if lv >= 2:
        rgb = np.round(rgb * (lv - 1)) / (lv - 1)
    # lines
    ol = float(p["outline"])
    base = fill_lines(rgb, lines, mask)
    if ol <= 1.0:
        front = base * (1 - ol) + rgb * ol
        front = np.where(lines[..., None], front, rgb)
    else:
        thick = lines.copy()
        for dy, dx in N4:
            thick |= shift(lines, dy, dx, False)
        front = np.where(thick[..., None] & mask[..., None], 0.03, rgb)
        front = np.where(lines[..., None], 0.02, front)
    front = np.where(dr.rim_lines[..., None], base, front)
    back = base if int(round(p["back_style"])) == 1 else front
    front = bleed(front, mask)
    back = bleed(back, mask)
    atlas = np.concatenate([front, back], axis=1)
    alpha = np.ones(atlas.shape[:2] + (1,), np.float32)
    return np.concatenate([np.clip(atlas, 0, 1), alpha], -1).astype(np.float32)


def fill_lines(rgb, lines, mask, passes=12):
    """Replace line pixels with the colour of the region next to them."""
    out = rgb.copy()
    known = mask & ~lines
    for _ in range(passes):
        todo = lines & ~known
        if not todo.any():
            break
        acc = np.zeros_like(out)
        cnt = np.zeros(out.shape[:2], np.float32)
        for dy, dx in N8:
            k = shift(known, dy, dx, False)
            acc += shift(out, dy, dx, 0.0) * k[..., None]
            cnt += k
        new = todo & (cnt > 0)
        out[new] = acc[new] / cnt[new][:, None]
        known = known | new
    return out


def bleed(rgb, mask, passes=6):
    """Spread edge colours outward so the texture doesn't fringe."""
    out = rgb.copy()
    known = mask.copy()
    for _ in range(passes):
        acc = np.zeros_like(out)
        cnt = np.zeros(out.shape[:2], np.float32)
        for dy, dx in N8:
            k = shift(known, dy, dx, False)
            acc += shift(out, dy, dx, 0.0) * k[..., None]
            cnt += k
        new = ~known & (cnt > 0)
        out[new] = acc[new] / cnt[new][:, None]
        known = known | new
    return out


# ---------------------------------------------------------------- mesh

def inflate(d, rad, p):
    q = np.sqrt(np.clip(2 * d * rad - d * d, 0, None)) / np.maximum(rad, 1e-3)
    return p["inflate"] * rad * np.power(np.clip(q, 0, 1), p["puff"])


def build_mesh(mask, d, rad, p, parts=None):
    h_px, w_px = mask.shape
    height = inflate(d, rad, p)
    a = float(p.get("parts", 0))
    if parts is not None and a > 0.01:
        # each drawn part bulges on its own; the whole-outline shape stays
        # underneath (shrunk) so seams between parts don't cut through
        _, dp, rp = parts
        height = np.maximum(inflate(dp, rp, p), (1 - 0.7 * a) * height)
    height = blur(height, mask, p["height_smooth"])

    quad = mask[:-1, :-1] & mask[1:, :-1] & mask[:-1, 1:] & mask[1:, 1:]
    used = np.zeros_like(mask)
    used[:-1, :-1] |= quad
    used[1:, :-1] |= quad
    used[:-1, 1:] |= quad
    used[1:, 1:] |= quad
    # a used vertex is on the rim if one of its four quads is missing
    qpad = np.zeros((h_px + 1, w_px + 1), bool)
    qpad[1:-1, 1:-1] = quad
    full = qpad[:-1, :-1] & qpad[1:, :-1] & qpad[:-1, 1:] & qpad[1:, 1:]
    rim = used & ~full

    ys, xs = np.nonzero(used)
    if len(ys) < 4:
        raise ValueError("drawing outline is empty or too thin; try a lower threshold or more detail")
    top, bottom = ys.min(), ys.max()
    span = max(bottom - top, 1)
    scale = MODEL_HEIGHT / span
    cx = (xs.min() + xs.max()) / 2.0

    front_idx = -np.ones(mask.shape, np.int64)
    back_idx = -np.ones(mask.shape, np.int64)
    verts, uvs = [], []

    def place(y, x, depth):
        z = (bottom - y) * scale
        t = z / MODEL_HEIGHT
        grow = 1.0 + (p["top_scale"] - 1.0) * t * t
        return ((x - cx) * scale * p["width"] * grow, depth * scale * grow, z)

    for y, x in zip(ys.tolist(), xs.tolist()):
        hv = 0.0 if rim[y, x] else float(height[y, x])
        front_idx[y, x] = len(verts)
        verts.append(place(y, x, -hv))
        uvs.append(((x + 0.5) / w_px * 0.5, 1 - (y + 0.5) / h_px))
        if rim[y, x]:
            back_idx[y, x] = front_idx[y, x]
        else:
            back_idx[y, x] = len(verts)
            verts.append(place(y, x, hv * p["back_depth"]))
            uvs.append((0.5 + (x + 0.5) / w_px * 0.5, 1 - (y + 0.5) / h_px))

    faces, face_back = [], []
    qy, qx = np.nonzero(quad)
    for y, x in zip(qy.tolist(), qx.tolist()):
        a, b, c, e = (y, x), (y + 1, x), (y + 1, x + 1), (y, x + 1)
        faces.append([int(front_idx[v]) for v in (a, b, c, e)])
        face_back.append(False)
        faces.append([int(back_idx[v]) for v in (e, c, b, a)])
        face_back.append(True)

    me = bpy.data.meshes.new("model")
    me.from_pydata(verts, [], faces)
    me.validate()
    uv = me.uv_layers.new(name="UVMap")
    # per-loop UVs: back faces read the back half of the atlas even on rim
    # vertices, which front and back share
    for poly, is_back in zip(me.polygons, face_back):
        for li in poly.loop_indices:
            vi = me.loops[li].vertex_index
            u, v = uvs[vi]
            if is_back and u < 0.5:
                u += 0.5
            elif not is_back and u >= 0.5:
                u -= 0.5
            uv.data[li].uv = (u, v)
    obj = bpy.data.objects.new("model", me)
    bpy.context.scene.collection.objects.link(obj)

    bm = bmesh.new()
    bm.from_mesh(me)
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    for _ in range(int(p["mesh_smooth"])):
        bmesh.ops.smooth_vert(bm, verts=bm.verts, factor=0.5,
                              use_axis_x=True, use_axis_y=True, use_axis_z=True)
    bm.to_mesh(me)
    bm.free()

    activate(obj)
    if p["lowpoly"] > 0.01:
        mod = obj.modifiers.new("lowpoly", "DECIMATE")
        mod.ratio = max(0.02, 1.0 - 0.98 * float(p["lowpoly"]))
        bpy.ops.object.modifier_apply(modifier=mod.name)
    if int(round(p["flat_shading"])):
        bpy.ops.object.shade_flat()
    else:
        bpy.ops.object.shade_smooth()
    return obj, scale, cx, bottom


def activate(obj):
    for o in bpy.context.scene.objects:
        o.select_set(False)
    obj.select_set(True)
    bpy.context.view_layer.objects.active = obj


def add_material(obj, atlas, p, name):
    h, w = atlas.shape[:2]
    img = bpy.data.images.new(name, w, h, alpha=True)
    img.pixels.foreach_set(atlas[::-1].ravel())
    img.pack()
    mat = bpy.data.materials.new(name)
    mat.use_nodes = True
    nt = mat.node_tree
    bsdf = nt.nodes.get("Principled BSDF")
    tex = nt.nodes.new("ShaderNodeTexImage")
    tex.image = img
    tex.interpolation = "Closest" if int(round(p["posterize"])) >= 2 else "Linear"
    nt.links.new(tex.outputs["Color"], bsdf.inputs["Base Color"])
    bsdf.inputs["Roughness"].default_value = float(p["roughness"])
    obj.data.materials.append(mat)
    return img


# ---------------------------------------------------------------- rig

def skeleton_graph(skel):
    pts = {(int(y), int(x)) for y, x in zip(*np.nonzero(skel))}
    nbrs = {}
    for y, x in pts:
        out = []
        for dy, dx in N8:
            n = (y + dy, x + dx)
            if n not in pts:
                continue
            # skip a diagonal step when an L-shaped pair of steps exists, so
            # staircase lines don't look like branch points
            if dy and dx and ((y + dy, x) in pts or (y, x + dx) in pts):
                continue
            out.append(n)
        nbrs[(y, x)] = out
    return nbrs


def prune(nbrs, min_len):
    """Remove short twigs that end in a free end."""
    for _ in range(3):
        ends = [v for v, n in nbrs.items() if len(n) == 1]
        removed = False
        for e in ends:
            if e not in nbrs:
                continue
            path = [e]
            prev, cur = None, e
            while True:
                nxt = [n for n in nbrs[cur] if n != prev]
                if len(nbrs[cur]) != 2 and cur != e or not nxt:
                    break
                prev, cur = cur, nxt[0]
                path.append(cur)
                if len(path) > min_len:
                    break
            if len(path) <= min_len and len(nbrs.get(cur, [])) > 2:
                for v in path[:-1]:
                    for n in nbrs.pop(v, []):
                        if n in nbrs:
                            nbrs[n] = [m for m in nbrs[n] if m != v]
                removed = True
        if not removed:
            break
    return nbrs


def build_rig(obj, mask, d, rad, scale, cx, bottom, p):
    skel = skeleton(mask)
    nbrs = prune(skeleton_graph(skel), int(p["prune"]))
    if len(nbrs) < 2:
        return None, "outline too small for a rig"
    root = max(nbrs, key=lambda v: d[v])
    # BFS tree over skeleton pixels
    parent = {root: None}
    order = [root]
    q = deque([root])
    while q:
        v = q.popleft()
        for n in nbrs[v]:
            if n not in parent:
                parent[n] = v
                order.append(n)
                q.append(n)
    children = {}
    for v, par in parent.items():
        if par is not None:
            children.setdefault(par, []).append(v)

    def pos(v):
        y, x = v
        z = (bottom - y) * scale
        t = z / MODEL_HEIGHT
        grow = 1.0 + (p["top_scale"] - 1.0) * t * t
        return Vector(((x - cx) * scale * p["width"] * grow, 0.0, z))

    bone_len = max(3, int(p["bone_len"]))
    # chains: walk from each branch point outward, cutting every bone_len px
    segments = []  # (start_pixel, end_pixel, parent_segment_index)
    stack = [(root, c, -1) for c in children.get(root, [])]
    while stack:
        start, first, par_seg = stack.pop()
        path = [start, first]
        cur = first
        at_fork = start == root or len(children.get(start, [])) > 1
        r0 = rad[start]
        while len(children.get(cur, [])) == 1 and len(path) - 1 < bone_len:
            cur = children[cur][0]
            path.append(cur)
            # leaving a thick part (torso to arm): end the bone at the edge
            # so the limb gets its own bone instead of one through the chest
            if at_fork and len(path) > 3 and rad[cur] < 0.6 * r0:
                break
        kids = children.get(cur, [])
        if len(path) - 1 < max(2, bone_len // 3) and len(kids) > 1:
            # a tiny stub before a fork: let the branches start where it did
            for c in kids:
                stack.append((start, c, par_seg))
            continue
        segments.append((start, cur, par_seg))
        idx = len(segments) - 1
        for c in kids:
            stack.append((cur, c, idx))
        if len(segments) > 120:
            break

    segments = merge_stubs(segments, bone_len)

    arm_data = bpy.data.armatures.new("rig")
    arm = bpy.data.objects.new("rig", arm_data)
    bpy.context.scene.collection.objects.link(arm)
    activate(arm)
    bpy.ops.object.mode_set(mode="EDIT")
    eb = arm_data.edit_bones
    hips = eb.new("root")
    rp = pos(root)
    hips.head = rp
    hips.tail = rp + Vector((0, 0, max(0.05, bone_len * scale * 0.5)))
    made = []
    for i, (a, b, par) in enumerate(segments):
        bone = eb.new("bone_%03d" % i)
        bone.head = pos(a)
        bone.tail = pos(b)
        if (bone.tail - bone.head).length < 1e-4:
            bone.tail = bone.head + Vector((0, 0, 0.01))
        bone.parent = made[par] if par >= 0 else hips
        bone.use_connect = False
        made.append(bone)
    bpy.ops.object.mode_set(mode="OBJECT")

    for o in bpy.context.scene.objects:
        o.select_set(False)
    obj.select_set(True)
    arm.select_set(True)
    bpy.context.view_layer.objects.active = arm
    bpy.ops.object.parent_set(type="ARMATURE_AUTO")
    weighted = weighted_share(obj)
    note = ""
    if weighted < 0.95:
        # bone heat failed somewhere; fall back to envelopes
        obj.vertex_groups.clear()
        obj.select_set(True)
        arm.select_set(True)
        bpy.context.view_layer.objects.active = arm
        bpy.ops.object.parent_set(type="ARMATURE_ENVELOPE")
        weighted = weighted_share(obj)
        note = "bone heat failed, used envelope weights"
    return arm, note or ("%d bones" % (len(made) + 1))


def merge_stubs(segments, bone_len):
    """Fold very short end bones into their parent bone."""
    def length(a, b):
        return math.hypot(a[0] - b[0], a[1] - b[1])

    has_kids = {par for _, _, par in segments if par >= 0}
    drop = set()
    segs = [list(s) for s in segments]
    for i, (a, b, par) in enumerate(segments):
        if i in has_kids or par < 0 or length(a, b) >= max(2, bone_len / 3.0):
            continue
        if sum(1 for _, _, q in segments if q == par) == 1:
            segs[par][1] = b
            drop.add(i)
    remap, out = {}, []
    for i, s in enumerate(segs):
        if i not in drop:
            remap[i] = len(out)
            out.append(s)
    return [(a, b, remap.get(par, -1) if par >= 0 else -1) for a, b, par in out]


def bone_lines(arm):
    """Bones as (x, z) head/tail pairs, for drawing the rig over a preview."""
    if not arm:
        return []
    return [[round(b.head_local.x, 3), round(b.head_local.z, 3),
             round(b.tail_local.x, 3), round(b.tail_local.z, 3)]
            for b in arm.data.bones]


def weighted_share(obj):
    me = obj.data
    if not len(me.vertices):
        return 0.0
    n = sum(1 for v in me.vertices if any(g.weight > 1e-4 for g in v.groups))
    return n / len(me.vertices)


# ---------------------------------------------------------------- render/export

def setup_render(size, engine):
    sc = bpy.context.scene
    sc.render.resolution_x = size
    sc.render.resolution_y = size
    sc.render.film_transparent = False
    if engine == "CYCLES":
        sc.render.engine = "CYCLES"
        sc.cycles.samples = 24
        sc.cycles.device = "CPU"
        sun = bpy.data.lights.new("sun", "SUN")
        sun.energy = 3.0
        so = bpy.data.objects.new("sun", sun)
        so.rotation_euler = (math.radians(50), 0, math.radians(30))
        sc.collection.objects.link(so)
    else:
        sc.render.engine = "BLENDER_WORKBENCH"
        sh = sc.display.shading
        sh.light = "STUDIO"
        try:
            sh.studio_light = "outdoor.sl"  # brighter, truer colours than the default
        except TypeError:
            pass
        sh.color_type = "TEXTURE"
        sh.show_cavity = True
        sh.show_object_outline = True
        sh.background_type = "VIEWPORT"
        sh.background_color = (0.86, 0.84, 0.8)
    if not sc.world:
        sc.world = bpy.data.worlds.new("world")
    sc.world.color = (0.86, 0.84, 0.8)
    sc.view_settings.view_transform = "Standard"


def render_views(obj, out, size):
    sc = bpy.context.scene
    cam_data = bpy.data.cameras.new("cam")
    cam_data.lens = 50
    cam = bpy.data.objects.new("cam", cam_data)
    sc.collection.objects.link(cam)
    sc.camera = cam
    bb = [obj.matrix_world @ Vector(c) for c in obj.bound_box]
    lo = Vector((min(v.x for v in bb), min(v.y for v in bb), min(v.z for v in bb)))
    hi = Vector((max(v.x for v in bb), max(v.y for v in bb), max(v.z for v in bb)))
    center = (lo + hi) / 2
    size = hi - lo
    radius = max(size.z, size.x, size.y) / 2 + 0.05
    dist = radius / math.tan(cam_data.angle / 2) * 1.12
    for name, yaw in (("front", -25.0), ("back", 155.0), ("side", -90.0)):
        a = math.radians(yaw)
        direction = Vector((math.sin(a), -math.cos(a), 0.15)).normalized()
        cam.location = center + direction * dist
        cam.rotation_euler = (center - cam.location).to_track_quat("-Z", "Y").to_euler()
        sc.render.filepath = os.path.join(out, name + ".png")
        bpy.ops.render.render(write_still=True)


def export(obj, arm, out, exports):
    for o in bpy.context.scene.objects:
        o.select_set(False)
    obj.select_set(True)
    if arm:
        arm.select_set(True)
    if "glb" in exports:
        bpy.ops.export_scene.gltf(filepath=os.path.join(out, "model.glb"),
                                  export_format="GLB", use_selection=True,
                                  export_yup=True, export_apply=False)
    if "blend" in exports:
        bpy.ops.wm.save_as_mainfile(filepath=os.path.join(out, "model.blend"),
                                    compress=True, copy=True)


# ---------------------------------------------------------------- job

def clean_params(raw):
    p = dict(DEFAULTS)
    for k, v in (raw or {}).items():
        if k in p:
            try:
                p[k] = float(v)
            except (TypeError, ValueError):
                pass
    return p


def run_variant(dr, var, out_root, render, exports):
    t0 = time.time()
    vid = var["id"]
    out = os.path.join(out_root, vid)
    os.makedirs(out, exist_ok=True)
    p = clean_params(var.get("params"))
    bpy.ops.wm.read_factory_settings(use_empty=True)
    setup_render(int(render.get("size", 320)), render.get("engine", "WORKBENCH"))
    mask, d, rad = dr.grid(p["detail"], p["threshold"])
    parts = dr.part_grid(p["detail"], p["threshold"]) if p["parts"] > 0.01 else None
    obj, scale, cx, bottom = build_mesh(mask, d, rad, p, parts)
    add_material(obj, make_texture(dr, p), p, "skin_" + vid)
    arm, rig_note = (None, "no rig")
    if int(round(p["rig"])):
        arm, rig_note = build_rig(obj, mask, d, rad, scale, cx, bottom, p)
    render_views(obj, out, int(render.get("size", 320)))
    export(obj, arm, out, exports)
    info = {
        "id": vid,
        "ok": True,
        "verts": len(obj.data.vertices),
        "faces": len(obj.data.polygons),
        "bones": len(arm.data.bones) if arm else 0,
        "rig": rig_note,
        "seconds": round(time.time() - t0, 2),
        "bone_lines": bone_lines(arm),
    }
    with open(os.path.join(out, "info.json"), "w") as f:
        json.dump(info, f)
    return info


def main():
    argv = sys.argv[sys.argv.index("--") + 1:] if "--" in sys.argv else []
    if not argv:
        print("usage: blender -b -P generate.py -- job.json")
        sys.exit(2)
    with open(argv[0]) as f:
        job = json.load(f)
    dr = Drawing(job["drawing"])
    variants = job.get("variants", [])
    render = job.get("render", {})
    exports = job.get("exports", ["glb"])
    failed = 0
    for i, var in enumerate(variants):
        try:
            run_variant(dr, var, job["out"], render, exports)
        except Exception as exc:  # one bad variant must not stop the batch
            failed += 1
            out = os.path.join(job["out"], var.get("id", "x"))
            os.makedirs(out, exist_ok=True)
            with open(os.path.join(out, "info.json"), "w") as f:
                json.dump({"id": var.get("id"), "ok": False, "error": str(exc),
                           "trace": traceback.format_exc()[-2000:]}, f)
        print("DTA-PROGRESS %d/%d" % (i + 1, len(variants)), flush=True)
    sys.exit(1 if failed == len(variants) and variants else 0)


if __name__ == "__main__":
    main()
