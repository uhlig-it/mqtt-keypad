// Keypad label for the workshop alarm (ADR 0006).
// 5 x 9 cm portrait. Print at 100% scale, without "fit to page".
// The word PIN is a placeholder; the actual PIN is never printed.
// label-a4.typ imports `keypad-label` and adds cutlines on an A4 sheet.

#let keycap(body) = box(
  text(
    body,
    font: ("Menlo", "DejaVu Sans Mono", "Courier New"),
    size: 7pt,
    weight: "bold",
  ),
  inset: (x: 3pt, y: 1.5pt),
  radius: 2pt,
  stroke: 0.6pt + luma(120),
  fill: luma(238),
)

// Self-contained artwork, so label-a4.typ renders it identically.
#let keypad-label = {
  set text(
    font: ("Helvetica Neue", "Helvetica", "Arial"),
    size: 8pt,
    fill: black,
  )
  set par(leading: 0.55em)

  align(center)[
    #text(size: 12pt, weight: "bold")[Werkstatt-Alarm] \
    #text(size: 6.5pt, fill: luma(90))[Tastenbelegung]
  ]

  v(2pt)
  line(length: 100%, stroke: 0.5pt + luma(160))
  v(3pt)

  grid(
    columns: (auto, 1fr),
    column-gutter: 5pt,
    row-gutter: 2.5pt,
    align: (left, left),
    [#keycap[PIN] #keycap[Enter]], [Alarm entschärfen],
    [#keycap[\*0] #keycap[Enter]], [Alarm scharfstellen],
    grid.cell(colspan: 2)[#v(1pt)],
    [#keycap[2+] #keycap[Enter]], [Radio an],
    [#keycap[2-] #keycap[Enter]], [Radio aus],
    [#keycap[3+] #keycap[Enter]], [Strom an],
    [#keycap[3-] #keycap[Enter]], [Strom aus],
  )

  v(1fr)
  line(length: 100%, stroke: 0.5pt + luma(160))
  v(2pt)
  align(center)[
    #text(size: 6pt, fill: luma(90))[2–3 und \*0 nur bei entschärftem Alarm.] \
    #text(size: 6pt, fill: luma(90))[Radio: 2+/2- = Umschalten.]
  ]
}

#set page(
  width: 5cm,
  height: 9cm,
  margin: 4mm,
  fill: white,
)

#keypad-label
