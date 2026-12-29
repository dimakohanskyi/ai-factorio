# The models of the factory. Writes meshes.js; the browser needs no Blender.
#   blender -b -P web/src/map/factory/model.py
import base64, json, math, os, struct
import bpy, bmesh
from mathutils import Matrix, Vector

# colour and finish: m worn metal, p matte paint, e light
STEEL, DARK, MID = ('#aaa59b', 'm'), ('#57534d', 'm'), ('#7d776d', 'm')
BRASS, RUST, BLACK = ('#b98a3c', 'm'), ('#86502c', 'm'), ('#1d1b19', 'p')
ORANGE, YELLOW, RUBBER = ('#e8761c', 'm'), ('#e0a62c', 'm'), ('#4a4640', 'p')
GREEN, SCREEN, HOT = ('#7dff6a', 'e'), ('#58d6ff', 'e'), ('#ff9a2a', 'e')

models = {}   # model -> part -> (finish, colour) -> [positions, normals]
moves = {}    # model -> part -> pivot, axis, speed

def put(model, bm, mat, at=(0, 0, 0), rot=(0, 0, 0), part='body', bevel=0.0):
    """Adds one shape. Coordinates are Blender's (z up), relative to the pivot of the part."""
    me = bpy.data.meshes.new('s'); bm.to_mesh(me); bm.free()
    ob = bpy.data.objects.new('s', me); bpy.context.collection.objects.link(ob)
    if bevel:
        mod = ob.modifiers.new('b', 'BEVEL'); mod.width = bevel; mod.segments = 1; mod.limit_method = 'ANGLE'
    ev = ob.evaluated_get(bpy.context.evaluated_depsgraph_get()); out = ev.to_mesh()
    m = Matrix.Translation(at) @ (Matrix.Rotation(rot[2], 4, 'Z') @ Matrix.Rotation(rot[1], 4, 'Y') @ Matrix.Rotation(rot[0], 4, 'X'))
    r = m.to_3x3(); out.calc_loop_triangles()
    P, N = models.setdefault(model, {}).setdefault(part, {}).setdefault((mat[1], mat[0]), ([], []))
    normals = out.corner_normals
    for t in out.loop_triangles:
        for loop, vi in zip(t.loops, t.vertices):
            v = m @ out.vertices[vi].co; n = r @ normals[loop].vector
            P.extend((v.x, v.z, -v.y)); N.extend((n.x, n.z, -n.y))   # y up for three.js
    ev.to_mesh_clear(); bpy.data.objects.remove(ob); bpy.data.meshes.remove(me)

def box(model, at, size, mat, b=.04, **kw):
    bm = bmesh.new(); bmesh.ops.create_cube(bm, size=1)
    bmesh.ops.scale(bm, vec=size, verts=bm.verts)
    put(model, bm, mat, at, bevel=min(b, min(size) / 3), **kw)

def cyl(model, at, r, h, mat, r2=None, s=24, b=.02, **kw):
    bm = bmesh.new()
    bmesh.ops.create_cone(bm, cap_ends=True, segments=s, radius1=r, radius2=r if r2 is None else r2, depth=h)
    put(model, bm, mat, at, bevel=min(b, h / 3), **kw)

def prism(model, pts, at, h, mat, b=.02, **kw):
    bm = bmesh.new()
    face = bm.faces.new([bm.verts.new((x, y, -h / 2)) for x, y in pts])
    top = bmesh.ops.extrude_face_region(bm, geom=[face])['geom']
    bmesh.ops.translate(bm, vec=(0, 0, h), verts=[v for v in top if isinstance(v, bmesh.types.BMVert)])
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    put(model, bm, mat, at, bevel=b, **kw)

def pipe(model, a, b, r, mat, **kw):
    """A tube from a to b, with a flange at each end."""
    a, b = Vector(a), Vector(b); d = b - a
    q = d.to_track_quat('Z', 'Y').to_euler()
    cyl(model, (a + b) / 2, r, d.length, mat, s=14, rot=tuple(q), **kw)
    for p in (a, b):
        cyl(model, p, r * 1.5, r * .8, DARK, s=14, rot=tuple(q), **kw)

def bolts(model, centre, radius, n, r=.045, **kw):
    for i in range(n):
        a = i / n * math.tau + .2
        cyl(model, (centre[0] + math.cos(a) * radius, centre[1] + math.sin(a) * radius, centre[2]), r, .06, STEEL, s=6, b=.008, **kw)

def moving(model, part, pivot, axis='y', speed=1.0):
    """A part that turns. Its shapes are relative to the pivot (Blender coordinates); the axis is three.js's."""
    moves.setdefault(model, {})[part] = {'at': [pivot[0], pivot[2], -pivot[1]], 'axis': axis, 'speed': speed}

def gear(model, part, pivot, r, teeth, mat, speed=1.0):
    moving(model, part, pivot, 'y', speed)
    pts = []
    for i in range(teeth):
        a = i / teeth * math.tau
        for f, k in ((0, .84), (.18, 1.06), (.42, 1.06), (.6, .84)):
            t = a + f * math.tau / teeth; pts.append((math.cos(t) * r * k, math.sin(t) * r * k))
    prism(model, pts, (0, 0, 0), .13, mat, part=part)
    cyl(model, (0, 0, .08), r * .55, .05, DARK, part=part)
    cyl(model, (0, 0, .13), r * .2, .1, BRASS, part=part)
    for i in range(4):
        box(model, (0, 0, .1), (r * 1.3, .07, .04), mat, rot=(0, 0, i * math.pi / 4), part=part)
    bolts(model, (0, 0, .12), r * .38, 6, r=.03, part=part)

# ---------- one assembler of the Apply station: 3 x 3, the belt is on the -y side ----------
def assembler(M, ORANGE):
    box(M, (0, 0, .11), (2.96, 2.96, .22), DARK, b=.07)
    for i in range(9):   # hazard stripes on the front edge
        box(M, (-1.2 + i * .3, -1.485, .11), (.13, .02, .2), YELLOW if i % 2 == 0 else BLACK, b=.004)
    for sx in (-1, 1):
        for sy in (-1, 1):
            x, y = sx * 1.22, sy * 1.22
            box(M, (x, y, .34), (.48, .48, .26), MID, b=.06)
            cyl(M, (x, y, .66), .17, .42, STEEL, s=16)
            cyl(M, (x, y, .9), .21, .09, BRASS, s=8)
            cyl(M, (x, y, 1.0), .08, .14, DARK, s=10)
            bolts(M, (x, y, .5), .2, 4)
    cyl(M, (0, 0, .64), 1.4, .84, STEEL, s=8, b=.07, rot=(0, 0, math.pi / 8))
    cyl(M, (0, 0, .42), 1.46, .16, ORANGE, s=8, rot=(0, 0, math.pi / 8))
    cyl(M, (0, 0, .92), 1.45, .08, DARK, s=8, rot=(0, 0, math.pi / 8))
    cyl(M, (0, 0, 1.14), 1.36, .16, ORANGE, r2=1.22, s=8, b=.04, rot=(0, 0, math.pi / 8))
    cyl(M, (0, 0, 1.24), 1.1, .05, BLACK, s=32)
    bolts(M, (0, 0, 1.23), 1.18, 16)
    for i in range(8):   # panel plates, rivets and vent slats on the eight sides
        a = i * math.tau / 8; u = Vector((math.cos(a), math.sin(a), 0)); side = Vector((-u.y, u.x, 0))
        c = u * 1.3
        box(M, (c.x, c.y, .7), (.05, .72, .34), MID, rot=(0, 0, a), b=.015)
        for s in (-.3, .3):
            for z in (.58, .82):
                p = u * 1.33 + side * s
                cyl(M, (p.x, p.y, z), .028, .05, STEEL, s=6, rot=(0, math.pi / 2, a), b=.006)
        if i % 2:
            for k in range(4):
                p = u * 1.335
                box(M, (p.x, p.y, .61 + k * .065), (.03, .4, .028), BLACK, rot=(0, 0, a), b=.004)
    # the gear train
    gear(M, 'gear_a', (-.34, -.1, 1.34), .55, 14, ('#b9b2a4', 'm'), 1)
    gear(M, 'gear_b', (.48, .3, 1.36), .34, 9, BRASS, -1.55)
    gear(M, 'gear_c', (.42, -.52, 1.34), .26, 7, MID, -2)
    # front: control desk with a screen and lamps
    box(M, (0, -1.38, .56), (1.02, .26, .52), DARK, b=.05)
    box(M, (-.14, -1.53, .63), (.56, .03, .27), BLACK)
    for k, w in enumerate((.4, .26, .34)):
        box(M, (-.34 + w / 2, -1.55, .71 - k * .08), (w, .01, .028), SCREEN, b=0)
    for k, m in enumerate((GREEN, HOT, BRASS)):
        cyl(M, (.32, -1.53, .72 - k * .12), .04, .04, m, s=10, rot=(math.pi / 2, 0, 0))
    # back: pipes, a tank and a chimney
    pipe(M, (-1.0, 1.4, .36), (.95, 1.4, .36), .11, BRASS)
    pipe(M, (-.7, 1.4, .36), (-.7, 1.4, 1.0), .08, RUST)
    pipe(M, (-.7, 1.4, 1.0), (-.7, .95, 1.22), .08, RUST)
    cyl(M, (-.05, 1.3, 1.05), .24, .7, MID, s=20, b=.08)
    for z in (.85, 1.25):
        cyl(M, (-.05, 1.3, z), .26, .06, BRASS, s=20)
    cyl(M, (1.04, .95, 1.5), .15, .82, MID, r2=.12)
    for z in (1.2, 1.55):
        cyl(M, (1.04, .95, z), .18, .06, RUST)
    cyl(M, (1.04, .95, 1.95), .2, .1, DARK)

# ---------- one unit of belt along x ----------
def belt(M='belt', RAIL=('#d09a30', 'm')):
    box(M, (0, 0, .09), (1.0, .8, .1), BLACK, b=0)
    for sy in (-1, 1):
        box(M, (0, sy * .47, .13), (1.0, .11, .2), RAIL, b=.025)
        box(M, (0, sy * .47, .25), (.96, .06, .05), STEEL, b=.012)
        for x in (-.3, .3):
            cyl(M, (x, sy * .535, .13), .04, .03, DARK, s=8, rot=(math.pi / 2, 0, 0))
    box(M, (0, 0, .03), (.16, 1.14, .08), DARK, b=.02)
    for x in (-.25, .25):
        cyl(M, (x, 0, .1), .07, .9, MID, s=12, rot=(math.pi / 2, 0, 0))

def tread(M='tread', MARK=YELLOW):
    """A quarter of a unit: one link with its chevron. The page slides these."""
    box(M, (0, 0, .165), (.232, .8, .04), RUBBER, b=.012)
    for sy in (-1, 1):
        box(M, (0, sy * .13, .19), (.07, .32, .012), MARK, b=0, rot=(0, 0, sy * .7))

# ---------- shared shapes ----------
def torus(model, at, R, r, mat, seg=28, sides=8, sweep=math.tau, rot=(0, 0, 0), **kw):
    bm = bmesh.new(); full = sweep >= math.tau - .001; n = seg if full else seg + 1
    rings = [[bm.verts.new(((R + r * math.cos(b)) * math.cos(a), (R + r * math.cos(b)) * math.sin(a), r * math.sin(b)))
              for b in (j * math.tau / sides for j in range(sides))] for a in (i * sweep / seg for i in range(n))]
    for i in range(seg):
        for j in range(sides):
            a, b = rings[i], rings[(i + 1) % n]
            bm.faces.new((a[j], b[j], b[(j + 1) % sides], a[(j + 1) % sides]))
    bmesh.ops.recalc_face_normals(bm, faces=bm.faces)
    put(model, bm, mat, at, rot=rot, **kw)

def dome(model, at, r, mat, flip=False, **kw):
    bm = bmesh.new(); bmesh.ops.create_uvsphere(bm, u_segments=24, v_segments=12, radius=r)
    bmesh.ops.delete(bm, geom=[v for v in bm.verts if v.co.z < -.001], context='VERTS')
    if flip:
        bmesh.ops.scale(bm, vec=(1, 1, -.45), verts=bm.verts)
        back = bm.copy(); bmesh.ops.reverse_faces(back, faces=back.faces)
        put(model, back, mat, at, **kw)
    put(model, bm, mat, at, **kw)

def base(M, w=2.96, d=2.96, mat=DARK, stripes=True):
    box(M, (0, 0, .11), (w, d, .22), mat, b=.07)
    if stripes:
        n = int((w - .4) / .3)
        for i in range(n):
            box(M, (-(n - 1) * .15 + i * .3, -d / 2 - .005, .11), (.13, .02, .2), YELLOW if i % 2 == 0 else BLACK, b=.004)
    for sx in (-1, 1):
        for sy in (-1, 1):
            cyl(M, (sx * (w / 2 - .14), sy * (d / 2 - .14), .25), .07, .07, STEEL, s=6, b=.008)

def vents(M, at, w, n=4):
    for k in range(n):
        box(M, (at[0], at[1], at[2] + k * .075), (w, .03, .032), BLACK, b=.004)

def rivets(M, x0, x1, y, z, n):
    for i in range(n):
        cyl(M, (x0 + (x1 - x0) * i / (n - 1), y, z), .028, .04, STEEL, s=6, b=.006, rot=(math.pi / 2, 0, 0))

def lamp(M, at, col, h=.7):
    cyl(M, (at[0], at[1], at[2] + h / 2), .05, h, MID, s=8)
    cyl(M, (at[0], at[1], at[2] + h + .02), .11, .06, DARK, s=10)
    cyl(M, (at[0], at[1], at[2] + h + .11), .08, .13, (col, 'e'), s=10)
    cyl(M, (at[0], at[1], at[2] + h + .2), .1, .05, DARK, s=10)

def chimney(M, x, y, z, h, r=.17):
    cyl(M, (x, y, z + h / 2), r, h, MID, r2=r * .8)
    for k in (.3, .7):
        cyl(M, (x, y, z + h * k), r * 1.22, .07, RUST)
    cyl(M, (x, y, z + h + .03), r * 1.35, .1, DARK)
    bolts(M, (x, y, z + .04), r * 1.3, 6, r=.03)

WHITE, CREAM, CONCRETE = ('#e3dfd4', 'm'), ('#d9d2c2', 'p'), ('#8a867d', 'p')
RED = ('#c43a24', 'm')

def explorer():
    M = 'explorer'; base(M, 3.4)
    box(M, (0, .35, .9), (3, 1.7, 1.36), ('#8f8a80', 'm'), b=.14)
    box(M, (0, .35, 1.66), (2.6, 1.3, .2), ('#4d8fd6', 'm'), b=.08)
    box(M, (0, -.52, .95), (2.5, .1, 1.0), BLACK)
    for i in range(6):
        w = 1.6 - (i % 3) * .4
        box(M, (-.95 + w / 2 + (i % 2) * .15, -.58, 1.33 - i * .14), (w, .02, .045), ('#6dff9a', 'e'), b=0)
    for sx in (-1.38, 1.38):
        rivets(M, sx, sx, -.52, .5, 2); vents(M, (sx * .96, -.53, .9), .2, 6)
    box(M, (0, -1.08, .42), (2.6, .7, .4), MID, b=.08)
    for r in range(3):
        for i in range(12):
            box(M, (-1.05 + i * .19 + r * .03, -1.3 + r * .19, .65), (.13, .13, .06), CREAM, b=.015)
    cyl(M, (1.15, .7, 2.5), .04, 1.6, STEEL, s=8)
    for k, r in enumerate((.3, .22, .14)):
        torus(M, (1.15, .7, 2.6 + k * .28), r, .022, STEEL, seg=16, sides=5)
    cyl(M, (1.15, .7, 3.38), .11, .14, ('#ff4a2e', 'e'), s=10)
    for i in range(3):
        cyl(M, (-1.1 + i * .34, .6, 1.95), .11, .38, BRASS, s=12)
        cyl(M, (-1.1 + i * .34, .6, 2.18), .08, .12, ('#53b8ff', 'g'), s=12)

def engine():
    M = 'preflight'; base(M, 3.1, 2.9)
    box(M, (-.1, 0, .42), (2.3, 1.5, .44), MID, b=.08)
    cyl(M, (-.15, 0, 1.12), .72, 2.2, ('#8c8578', 'm'), s=28, b=.08, rot=(0, math.pi / 2, 0))
    for x in (-1.15, -.55, .1, .75):
        torus(M, (x, 0, 1.12), .73, .07, BRASS, rot=(0, math.pi / 2, 0))
        for i in range(10):
            a = i * math.tau / 10
            cyl(M, (x, math.cos(a) * .81, 1.12 + math.sin(a) * .81), .03, .09, STEEL, s=6, b=.006, rot=(0, math.pi / 2, 0))
    for i in range(4):
        cyl(M, (-.95 + i * .42, 0, 1.9), .14, .3, RUST, s=12); cyl(M, (-.95 + i * .42, 0, 2.08), .17, .07, DARK, s=12)
    pipe(M, (-.95, 0, 2.14), (.31, 0, 2.14), .05, BRASS)
    moving(M, 'wheel', (1.28, 0, 1.12), 'x', 4)
    torus(M, (0, 0, 0), .66, .09, DARK, rot=(0, math.pi / 2, 0), part='wheel')
    for i in range(3):
        box(M, (0, 0, 0), (.08, .1, 1.3), STEEL, rot=(i * math.pi / 3, 0, 0), part='wheel')
    cyl(M, (.05, 0, 0), .17, .24, BRASS, rot=(0, math.pi / 2, 0), part='wheel')
    box(M, (.1, -1.1, .55), (1.5, .24, .66), DARK, b=.05)
    for x in (-.3, .35):
        cyl(M, (x, -1.25, .62), .23, .06, DARK, s=20, rot=(math.pi / 2, 0, 0))
        cyl(M, (x, -1.29, .62), .18, .04, CREAM, s=20, rot=(math.pi / 2, 0, 0))
        box(M, (x + .05, -1.32, .66), (.14, .012, .025), RED, rot=(0, -.7, 0), b=0)
    chimney(M, -.9, .95, .22, 2.1)

def approval():
    M = 'approval'
    box(M, (0, 0, .13), (3.9, 3.4, .26), ('#6a6459', 'p'), b=.07)
    box(M, (0, 0, .28), (3.5, 3, .05), ('#8d6a2a', 'm'), b=.02)
    for sy in (-1.55, 1.55):
        for i in range(13):
            box(M, (-1.8 + i * .3, sy, .29), (.15, .26, .03), YELLOW if i % 2 else BLACK, b=.004)
    for sx in (-1.8, 1.8):
        for sy in (-1.55, 1.55):
            lamp(M, (sx, sy, .26), '#ffb02e', .75)
    box(M, (0, .85, .95), (1.9, .7, .14), BRASS, b=.04)
    for sx in (-.8, .8):
        box(M, (sx, .85, .59), (.16, .55, .6), DARK, b=.03); rivets(M, sx, sx, .55, .6, 2)
    for x, col in ((-.45, '#4f9e3a'), (.45, '#c43a24')):
        cyl(M, (x, .8, 1.07), .24, .1, DARK); cyl(M, (x, .8, 1.16), .17, .14, (col, 'm'), b=.05)
    box(M, (0, 1.12, 1.35), (.8, .12, .55), DARK); box(M, (0, 1.05, 1.35), (.68, .03, .43), ('#ffc53d', 'e'), b=0)

def plan_review():
    M = 'plan-review'; base(M)
    box(M, (0, 0, .42), (1.9, 1.9, .44), ('#7d66a6', 'm'), b=.12)
    vents(M, (0, -.96, .32), .7, 3)
    for sx in (-1, 1):
        for sy in (-1, 1):
            pipe(M, (sx * 1.15, sy * 1.15, .22), (sx * .52, sy * .52, 1.75), .07, STEEL)
    for z, r in ((.85, .66), (1.3, .56), (1.75, .5)):
        torus(M, (0, 0, z), r, .055, BRASS)
    moving(M, 'crystal', (0, 0, 1.25), 'y', 1.2)
    cyl(M, (0, 0, .28), .3, .55, ('#c08bff', 'e'), r2=0, s=6, b=0, part='crystal')
    cyl(M, (0, 0, -.28), 0, .55, ('#a65cff', 'e'), r2=.3, s=6, b=0, part='crystal')
    cyl(M, (0, 0, 2.0), .62, .16, MID, s=8); cyl(M, (0, 0, 2.14), .3, .14, BRASS, s=8)

def furnace():
    M = 'ci'; base(M, 3.1, 3)
    box(M, (0, 0, .75), (2.5, 2.3, 1.06), ('#77675a', 'p'), b=.14)
    box(M, (0, 0, 1.48), (2.15, 2.0, .44), ('#6b6660', 'm'), b=.16)
    for row in range(5):   # bricks on the front
        for i in range(8):
            x = -1.05 + i * .3 + (row % 2) * .15 - .07
            if abs(x) > .65 or row > 3:
                box(M, (x, -1.165, .34 + row * .2), (.27, .03, .17), ('#8a5f45', 'p') if (i + row) % 3 else ('#6f4c38', 'p'), b=.012)
    for x in (-.85, .85):
        box(M, (x, 0, .99), (.17, 2.42, 1.54), RUST, b=.04); rivets(M, x, x, -1.23, 1.55, 2)
    box(M, (0, -1.19, .66), (1.12, .1, .74), BLACK)
    box(M, (0, -1.24, .7), (.9, .05, .52), HOT, b=.02)
    box(M, (0, -1.27, .66), (.56, .05, .28), ('#ffe08a', 'e'), b=.02)
    for i in range(5):
        box(M, (-.36 + i * .18, -1.3, .7), (.045, .04, .58), DARK, b=.008)
    torus(M, (0, -1.22, 1.04), .56, .06, STEEL, seg=12, sides=6, sweep=math.pi, rot=(math.pi / 2, 0, 0))
    chimney(M, -.55, .5, 1.68, 1.55, .32)
    cyl(M, (.6, .35, 1.9), .25, .42, BRASS); dome(M, (.6, .35, 2.11), .25, BRASS)
    pipe(M, (.6, .35, 1.95), (.6, 1.25, 1.95), .08, BRASS)

def radar():
    M = 'gh-checks'; base(M)
    box(M, (0, -.05, .55), (2.1, 2.1, .68), ('#99a0a4', 'm'), b=.16)
    box(M, (.1, -1.12, .55), (1.1, .08, .42), BLACK)
    for i, col in enumerate(('#7dff6a', '#ffcf4a', '#7dff6a', '#ffcf4a')):
        box(M, (-.24 + i * .23, -1.17, .62), (.13, .03, .13), (col, 'e'), b=.01)
    vents(M, (.75, -1.11, .4), .3, 4)
    for x, y in ((.7, .6), (.45, -.5)):
        cyl(M, (x, y, 1.05), .2, .34, BRASS); torus(M, (x, y, 1.14), .21, .03, DARK, seg=16, sides=5)
    cyl(M, (-.3, .3, 1.2), .3, .65, MID, r2=.2); bolts(M, (-.3, .3, .92), .4, 8)
    moving(M, 'dish', (-.3, .3, 1.65), 'y', .8)
    box(M, (0, 0, 0), (.45, .55, .3), ('#8a8a86', 'm'), part='dish')
    tilt = (.95, 0, 0)
    dome(M, (0, -.15, .8), 1.15, ('#d6d2c8', 'm'), flip=True, rot=tilt, part='dish')
    torus(M, (0, -.15, .8), 1.15, .045, DARK, rot=tilt, part='dish')
    pipe(M, (0, -.05, .45), (0, -.8, 1.3), .03, STEEL, part='dish')
    cyl(M, (0, -.8, 1.3), .09, .16, RED, rot=tilt, part='dish')

def qa():
    M = 'qa'; base(M, mat=('#4a4a4c', 'm'))
    box(M, (0, 0, .46), (2.6, 2.6, .48), ('#a7a59f', 'm'), b=.16)
    for sx in (-1, 1):
        for sy in (-1, 1):
            box(M, (sx * 1.16, sy * 1.16, .6), (.42, .42, .72), MID, b=.07); cyl(M, (sx * 1.16, sy * 1.16, 1.05), .11, .18, BRASS, s=8)
    torus(M, (0, 0, .74), 1.1, .12, STEEL); bolts(M, (0, 0, .74), 1.22, 14)
    cyl(M, (0, 0, 1.1), .18, .9, MID)
    for z in (.95, 1.17, 1.39):
        torus(M, (0, 0, z), .3, .05, BRASS, seg=18, sides=6)
    dome(M, (0, 0, .72), 1.04, ('#59d0ff', 'g'))
    for i in range(3):
        torus(M, (0, 0, .72), 1.06, .04, STEEL, seg=16, sides=5, sweep=math.pi, rot=(math.pi / 2, 0, i * math.pi / 3))
    cyl(M, (0, 0, 1.8), .14, .12, DARK)
    box(M, (0, -1.34, .46), (1.1, .14, .34), DARK); box(M, (0, -1.42, .48), (.84, .02, .18), SCREEN, b=0)

def evidence():
    M = 'evidence'; base(M)
    box(M, (0, .2, .75), (2.6, 2.1, 1.06), ('#8f8a80', 'm'), b=.16)
    box(M, (0, .2, 1.36), (2.3, 1.8, .18), ('#d8ab22', 'm'), b=.06)
    for dy in (-.12, .12):
        pipe(M, (-1.0, -.88 + dy, 1.12), (1.0, -.88 + dy, 1.12), .11, STEEL)
    box(M, (0, -1.2, .5), (1.5, .8, .05), CREAM, rot=(.22, 0, 0), b=.01)
    for i in range(5):
        box(M, (-.1 - (i % 2) * .15, -.98 - i * .12, .576 - i * .027), (.9 - (i % 2) * .3, .045, .012), BLACK, rot=(.22, 0, 0), b=0)
    box(M, (0, .85, 1.75), (1.5, .08, .75), CREAM, rot=(-.25, 0, 0), b=.01)
    for i in range(4):
        cyl(M, (-.75 + i * .24, -.4, 1.5), .06, .08, (('#7dff6a', '#ffcf4a', '#53b8ff', '#7dff6a')[i], 'e'), s=10)
    gear(M, 'gear', (.75, .2, 1.5), .3, 9, BRASS, 2)
    for sx in (-1.31, 1.31):
        for k in range(4):
            box(M, (sx, .2, .5 + k * .1), (.03, 1.2, .045), BLACK, b=.004)
    lamp(M, (1.15, .95, 1.4), '#7dff6a', .25)

PADS = [(-.87, -1.15), (.87, -1.15), (-.87, .65), (.87, .65)]   # the four places of a lane (Blender y = -z)
def hub():
    M = 'hub'
    box(M, (0, 0, .13), (7.7, 4.2, .26), ('#6a6459', 'p'), b=.07)
    box(M, (0, 0, .5), (.16, 3.9, .5), MID, b=.03); box(M, (0, 1.98, .57), (7.5, .16, .62), MID, b=.03)
    for i in range(15):
        box(M, (-3.5 + i * .5, 1.98, .91), (.25, .18, .06), BLACK if i % 2 else YELLOW, b=.01)
    for side, col in ((-1.9, '#b5602a'), (1.9, '#4f8f3e')):
        for dx, dy in PADS:
            box(M, (side + dx, dy, .275), (1.4, 1.3, .03), (col, 'p'), b=.01)
            for sx in (-.64, .64):
                for sy in (-.59, .59):
                    box(M, (side + dx + sx, dy + sy, .3), (.14, .14, .03), STEEL, b=.008)
        box(M, (side, 1.88, .68), (1.6, .05, .3), BLACK)
        for i in range(4):
            box(M, (side - .54 + i * .36, 1.84, .68), (.22, .02, .1), (col, 'e'), b=0)
    for sx in (-3.72, 3.72):
        for sy in (-1.95, 1.95):
            lamp(M, (sx, sy, .26), '#ffb02e', .85)

def silo():
    M = 'merged'
    box(M, (0, 0, .15), (6.4, 6.4, .3), CONCRETE, b=.12); box(M, (0, 0, .36), (5.8, 5.8, .16), ('#98938a', 'p'), b=.08)
    cyl(M, (0, 0, .49), 2.45, .14, ('#d2a02c', 'm'), s=48); cyl(M, (0, 0, .54), 2.25, .12, ('#66625b', 'm'), s=48)
    cyl(M, (0, 0, .59), 1.75, .06, ('#0b0a09', 'p'), s=48)
    torus(M, (0, 0, .64), 1.82, .12, STEEL, seg=48); bolts(M, (0, 0, .62), 2.08, 24, r=.06)
    for i in range(16):
        a = i * math.tau / 16
        box(M, (math.cos(a) * 2.34, math.sin(a) * 2.34, .58), (.2, .42, .07), BLACK if i % 2 else YELLOW, rot=(0, 0, a), b=.01)
    for sx in (-1, 1):
        for sy in (-1, 1):
            x, y = sx * 2.55, sy * 2.55
            box(M, (x, y, .85), (.85, .85, .9), MID, b=.1); box(M, (x, y, 1.39), (.65, .65, .28), RED, b=.06)
            vents(M, (x, y - .44, .65), .45, 5); lamp(M, (x, y, 1.5), '#ff4a2e', .65)
            pipe(M, (x - sx * .5, y, .55), (x - sx * 1.4, y, .55), .09, BRASS)

def rocket():
    M = 'rocket'
    cyl(M, (0, 0, .2), .6, .4, MID, r2=.76)
    cyl(M, (0, 0, 1.5), .8, 2.2, WHITE, s=32); cyl(M, (0, 0, 1.34), .82, .28, RED, s=32)
    cyl(M, (0, 0, 2.88), .8, .55, WHITE, r2=.6, s=32); cyl(M, (0, 0, 3.48), .6, .65, RED, r2=.08, s=32)
    for z in (.45, 1.9, 2.55):
        torus(M, (0, 0, z), .81, .025, STEEL, seg=32, sides=5)
        for i in range(16):
            a = i * math.tau / 16
            cyl(M, (math.cos(a) * .81, math.sin(a) * .81, z + .09), .022, .04, STEEL, s=6, b=0, rot=(math.pi / 2, 0, a + math.pi / 2))
    for i in range(4):
        a = i * math.pi / 2 + math.pi / 4
        prism(M, [(.7, -.05), (1.3, -.05), (1.3, .05), (.7, .05)], (0, 0, .35), .5, RED, rot=(0, 0, a))
        box(M, (math.cos(a) * .95, math.sin(a) * .95, .8), (.45, .09, .5), RED, rot=(0, 0, a))
    torus(M, (0, -.8, 2.15), .24, .06, BRASS, rot=(math.pi / 2, 0, 0))
    cyl(M, (0, -.79, 2.15), .2, .08, ('#53b8ff', 'g'), rot=(math.pi / 2, 0, 0))

def lab():
    M = 'lab'; TEAL = ('#2fb5a5', 'm')
    box(M, (0, 0, .15), (6, 7.2, .3), CONCRETE, b=.12); box(M, (0, 0, .34), (5.4, 6.6, .12), ('#5f6d6b', 'p'), b=.06)
    for x in (-1.75, 0, 1.75):
        cyl(M, (x, 1.5, .58), .82, .4, MID); torus(M, (x, 1.5, .8), .7, .08, TEAL); bolts(M, (x, 1.5, .8), .78, 10)
        cyl(M, (x, 1.5, 1.63), .6, 1.7, ('#35e0c0', 'g'), s=28)
        for k in range(3):
            cyl(M, (x + (k - 1) * .2, 1.5 - (k % 2) * .15, 1.2 + k * .4), .08, .08, ('#8fffe8', 'e'), s=8)
        cyl(M, (x, 1.5, 2.48), .72, .24, STEEL); cyl(M, (x, 1.5, 2.72), .2, .2, BRASS)
    pipe(M, (-1.75, 1.5, 2.85), (1.75, 1.5, 2.85), .09, BRASS)
    box(M, (-.7, -1.5, .76), (3.1, 1.5, .75), ('#99a0a4', 'm'), b=.1)
    box(M, (-1.2, -1.0, 1.62), (1.7, .2, 1.0), DARK, b=.05); box(M, (-1.2, -1.12, 1.62), (1.45, .06, .74), ('#35e0c0', 'g'), b=.01)
    for i in range(8):
        box(M, (-1.95 + i * .2, -1.75, 1.16), (.14, .3, .05), CREAM, b=.01)
    cyl(M, (.3, -1.5, 1.37), .22, .5, BRASS, r2=.1); dome(M, (.3, -1.5, 1.62), .14, ('#35e0c0', 'g'))
    cyl(M, (1.8, -1.4, .63), .75, .5, MID)
    gear(M, 'gear_a', (1.8, -1.4, .98), .62, 14, ('#b9b2a4', 'm'), 1.6)
    gear(M, 'gear_b', (1.8, -.35, .98), .36, 9, BRASS, -2.6)

def control():
    M = 'control'; P6 = '#53b8ff'
    box(M, (0, 0, .15), (6, 4.8, .3), CONCRETE, b=.12); box(M, (0, 0, .34), (5.4, 4.2, .12), ('#5f6d6b', 'p'), b=.06)
    box(M, (0, 1, 1.23), (4.4, 1, 1.7), ('#5d6a73', 'm'), b=.1); box(M, (0, .47, 1.25), (4, .08, 1.3), ('#0d1216', 'p'), b=.02)
    for i, q in enumerate((.35, .6, .45, .85, 1.1, .7, .95, .55, .8, .65, 1)):
        box(M, (-1.7 + i * .34, .42, .7 + q / 2), (.22, .03, q), ('#ffb547' if i in (4, 10) else P6, 'e'), b=0)
    for x in (-2.1, 2.1):
        rivets(M, x, x, .47, .6, 2)
    vents(M, (-1.5, .49, .45), .8, 2); vents(M, (1.5, .49, .45), .8, 2)
    box(M, (0, -.9, .63), (4, .9, .5), MID, b=.08)
    for i in range(10):
        cyl(M, (-1.53 + i * .34, -1.0, .91), .09, .07, ('#7dff6a' if i % 3 else '#ffcf4a', 'e'), s=10)
        box(M, (-1.53 + i * .34, -.68, .9), (.06, .24, .05), DARK, b=.01)
        cyl(M, (-1.53 + i * .34, -.66 - (i % 3) * .05, .96), .05, .1, RED, s=8)
    lamp(M, (2.45, 1, .38), P6, 1.8)
    for x in (-1.4, 0, 1.4):
        cyl(M, (x, 1.1, 2.18), .28, .2, DARK); gauge_z = 2.3
        cyl(M, (x, 1.1, gauge_z), .22, .05, CREAM); box(M, (x + .06, 1.1, gauge_z + .04), (.16, .03, .015), RED, rot=(0, 0, .8), b=0)

def inserter(M, arm, arm2):
    """The arm points at the belt (Blender -y). It swings about its foot."""
    box(M, (0, 0, .08), (.62, .62, .16), DARK); bolts(M, (0, 0, .17), .3, 4)
    cyl(M, (0, 0, .22), .22, .16, MID)
    moving(M, 'arm', (0, 0, .28), 'swing', 1)
    cyl(M, (0, 0, .1), .17, .2, arm, part='arm')
    pipe(M, (0, 0, .15), (0, -.55, .65), .06, arm, part='arm')
    pipe(M, (0, -.55, .65), (0, -1.05, .38), .045, arm2, part='arm')
    cyl(M, (0, -.55, .65), .11, .2, STEEL, s=12, rot=(0, math.pi / 2, 0), part='arm')
    for x in (-.09, .09):
        box(M, (x, -1.08, .24), (.05, .1, .26), STEEL, b=.01, part='arm')

def turn(M='turn', RAIL=('#d09a30', 'm')):
    """A quarter of a circle of rails, radius .5, about the origin: from angle 0 to 90."""
    for r, z, h, mat in ((.97, .13, .2, RAIL), (.03, .13, .2, RAIL)):
        n = 8
        for i in range(n):
            a = (i + .5) / n * math.pi / 2
            box(M, (math.cos(a) * r, math.sin(a) * r, z), (.11 if r > .5 else .08, max(.04, r * math.pi / 2 / n + .012), h), mat, rot=(0, 0, a), b=.012)
    pts = [(math.cos(i / 10 * math.pi / 2) * .93, math.sin(i / 10 * math.pi / 2) * .93) for i in range(11)]
    pts += [(math.cos(i / 10 * math.pi / 2) * .07, math.sin(i / 10 * math.pi / 2) * .07) for i in range(10, -1, -1)]
    prism(M, pts, (0, 0, .09), .1, BLACK, b=0)

assembler('apply', ORANGE); assembler('intake', ('#2f9a92', 'm')); assembler('propose', ('#3273d0', 'm'))
for build in (belt, tread, turn, explorer, engine, approval, plan_review, furnace, radar, qa, evidence, hub, silo, rocket, lab, control):
    build()
RR = ('#c23c26', 'm')
belt('belt_red', RR); tread('tread_red', ('#f0503a', 'm')); turn('turn_red', RR)
def crate(M, col):
    c = (col, 'm')
    box(M, (0, 0, .48), (.96, .96, .86), c, b=.05)
    for x in (-.47, .47):
        for y in (-.47, .47):
            box(M, (x, y, .49), (.15, .15, .98), DARK, b=.03)
    for z in (.07, .92):
        for a in (-.47, .47):
            box(M, (0, a, z), (.9, .13, .13), DARK, b=.03); box(M, (a, 0, z), (.13, .9, .13), DARK, b=.03)
    for r in (-.785, .785):
        box(M, (0, 0, .93), (1.16, .13, .06), DARK, rot=(0, 0, r), b=.015)
    box(M, (0, -.49, .5), (.5, .04, .34), CREAM, b=.01); box(M, (0, 0, .96), (.34, .34, .05), CREAM, b=.01)
    for x in (-.4, .4):
        rivets(M, x, x, -.55, .9, 2)

for name, col in (('quick', '#e2402e'), ('normal', '#2e9be6'), ('large', '#a64de0')):
    crate('crate_' + name, col)
box('badge', (0, 0, 1.01), (.3, .3, .07), ('#ff4a2e', 'e'), b=.01)

inserter('inserter', ('#e0a52c', 'm'), ('#f0b93c', 'm')); inserter('inserter_red', ('#c33a22', 'm'), ('#d8492e', 'm'))


def b64(fmt, values):
    return base64.b64encode(struct.pack('<%d%s' % (len(values), fmt), *values)).decode()

def mesh(finish, color, P, N):
    """Quantised and indexed: equal vertices are stored once."""
    seen, p, n, index = {}, [], [], []
    for i in range(0, len(P), 3):
        vp = tuple(round(v * 2000) for v in P[i:i + 3]); vn = tuple(round(v * 127) for v in N[i:i + 3])
        k = (vp, vn)
        if k not in seen:
            seen[k] = len(seen); p.extend(vp); n.extend(vn)
        index.append(seen[k])
    assert len(seen) < 65536, 'too many vertices in one mesh'
    return {'finish': finish, 'color': color, 'p': b64('h', p), 'n': b64('b', n), 'i': b64('H', index)}

out = {name: {part: {**moves.get(name, {}).get(part, {}),
                     'meshes': [mesh(f, c, P, N) for (f, c), (P, N) in mats.items()]}
              for part, mats in parts.items()}
       for name, parts in models.items()}
path = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'meshes.js')
with open(path, 'w') as f:
    f.write('// Written by model.py. Do not edit.\nexport default ' + json.dumps(out, separators=(',', ':')) + '\n')
print('models', len(out), 'triangles', sum(len(P) // 9 for p in models.values() for m in p.values() for P, _ in m.values()), 'bytes', os.path.getsize(path))
