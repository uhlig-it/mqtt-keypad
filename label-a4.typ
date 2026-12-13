// A4 print sheet for the keypad label (ADR 0006).
// The label itself is the same 5 x 9 cm artwork as label.typ; this sheet adds
// a dashed cutline and a 50 mm scale check. Print at 100% ("Actual size", not
// "fit to page") and cut along the dashed line.

#import "label.typ": keypad-label

#set page(paper: "a4", margin: 0mm, fill: white)
#set text(font: ("Helvetica Neue", "Helvetica", "Arial"))

#let label-width = 5cm
#let label-height = 9cm
#let label-x = (21cm - label-width) / 2
#let label-y = 2cm

#place(
  top + left,
  dx: label-x,
  dy: label-y,
  box(
    width: label-width,
    height: label-height,
    stroke: (paint: luma(80), thickness: 0.6pt, dash: "dashed"),
  )[
    #pad(x: 4mm, y: 4mm, keypad-label)
  ],
)

#place(
  top + left,
  dx: 0mm,
  dy: label-y + label-height + 8mm,
  box(width: 21cm)[
    #align(center)[
      #text(size: 7pt, fill: luma(90))[Auf A4 mit 100 % drucken (nicht skalieren).] \
      #text(size: 7pt, fill: luma(90))[An der gestrichelten Linie entlang schneiden.]
    ]
    #v(5mm)
    #align(center)[
      #line(length: 50mm, stroke: 0.4pt + luma(150))
      #v(-0.6em)
      #text(size: 6pt, fill: luma(120))[50 mm]
    ]
  ],
)
