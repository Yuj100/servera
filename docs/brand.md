# The Servera mark

A circle split in two by a road shaped like an S.

![The Servera mark](../brand/servera-mark.svg)

## The story

The circle is a whole world: your servers, your projects, everything you run. The road is the way
through it, and it is yours: it starts wide where you stand (lower left) and narrows where it goes
(upper right), as a road does in perspective. Its shape is an S, for Servera, and a nod to the rails
many of us came from, without copying them.

The road is laid the way railways and highways lay a curve: it turns gradually from straight to its
tightest and back to straight, so nothing on it ever jerks. Both bends are the same bend, turned half
a circle. That is the product's promise too: moving your apps should feel like that road, smooth all
the way.

## Construction

Nothing in the mark is drawn by hand; [`brand/source/mark.py`](../brand/source/mark.py) computes it:

- A circle of radius 12.4 in a 32-unit box.
- The road's centre line: its curvature grows from zero at the centre (where the S changes hand),
  peaks a third of the way out and falls to zero again before the edge, so the road leaves the circle
  straight. Each bowl turns 120°. The lower bowl is the upper one turned 180°.
- The road's width grows from 1.7 at the far end to 6.2 at the near end, along a smoothstep, so it
  has no corner either.
- Each half is one filled path: the road's edge as about 30 cubic Béziers, closed by the circle's arc.
  No masks or clipping, so it renders the same in a browser, a design tool and a favicon.

To change the mark, change the numbers at the top of `mark.py` and run it, then render the PNGs:

```bash
python3 brand/source/mark.py
```

```bash
brand/source/rasterize.sh
```

`mark.py` writes the SVGs in `brand/`, `web/public/favicon.svg` and `web/src/app/mark.ts` (the paths
the dashboard draws, and the road as points for [the entrance](#the-entrance)). `rasterize.sh`
renders the PNG icons with headless Chrome.

The installers draw the mark in a terminal as the dashboard's dot field, in Braille cells
([ADR 0093](adr/0093-the-installers-open-with-the-mark.md)). After changing the mark, write it into
`scripts/install.sh` and `scripts/install-cli.sh` again:

```bash
brand/source/terminal-mark.sh
```

## Files

| File | Use |
|---|---|
| `brand/servera-mark.svg` | The mark in ink (`#0a0a0b`), on light backgrounds |
| `brand/servera-mark-white.svg` | The mark in white, on dark backgrounds and photos |
| `brand/servera-icon.svg`, `brand/servera-icon-1024.png` | App icon: full bleed, the platform rounds the corners |
| `web/public/favicon.svg` | Tab icon; dark ink in light mode, light in dark mode |
| `web/public/apple-touch-icon.png`, `icon-192.png`, `icon-512.png` | Home screen and web app icons |

## Use

- **One colour.** The mark is a single colour: ink on light, white (or `#f5f5f7`) on dark. No
  gradients, outlines, shadows or second colours inside it.
- **Size.** It reads down to 16 px. Below 24 px, use the mark alone, without the name.
- **Clear space.** Keep at least a quarter of the circle's diameter free around it.
- **Lockup.** The mark, then "Servera" in the system font at weight 600 with tight tracking
  (−0.03em), the name's cap height about half the mark's diameter, the gap a third of the diameter.
- **Don't** rotate, mirror, stretch or recolour it, close the road, or put the road in a different
  colour from the halves: the road is the background showing through.

## Motion

The mark has one movement: the road opens. The circle starts whole, and the road is uncovered from
where you stand to where it goes, along its own line, so the front of the opening stays square to the
road (1.1 s, ease-in-out). It plays:

- in the dashboard's bar, once after the page loads (not on every page change);
- as the loader for a whole page or the project canvas: the road opens, rests, and closes again
  behind from the same end, like a road travelled, for as long as the wait lasts (2.4 s a cycle).
  Lists and panels inside a page keep their skeletons, which show the shape of what is coming.

Reduced Motion shows the mark open and still. The animation is a wide stroke along the centre line,
clipped to the road, whose dash slides off; it is not drawn with an SVG mask, because Chrome does not
repaint animations inside masks.

## The entrance

Once in an installation's life, while its first account is made, the page stands on the mark's road.
The mark is a field of square dots there, so large that the window shows only the banks of its road,
and one light makes it visible: it comes up the road from where you stand as the page opens (1.8 s),
then goes slowly to and fro. The words stand on the road, and the dots keep away from them.

Whoever comes in from there is carried by it: the mark steps back until it stands whole in the window,
its dots turn solid, the page appears around it, and it lands in its place in the bar (0.95 s).

Signing in, an invitation, letting a terminal in, and the pages that say something is missing or out
of reach have the mark, their words and one button, and no picture: people come to them often, and to
do one thing.

It is one colour on the page's ground like the mark itself, dark on light and light on dark. The
graphics card draws it, 30 times a second once the light has arrived. It stands still for Reduced
Motion, without a graphics card, and when nobody has touched the page for two minutes; without WebGL
the page is there without it. `web/src/components/markRoad.ts` says where the road and the light are,
`markPicture.ts` draws them, and `web/src/features/auth/door.ts` is the way in.
