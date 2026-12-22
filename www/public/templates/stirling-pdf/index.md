# Stirling-PDF on Servera

Merge, split, convert, sign and edit PDF files in the browser.

- Category: Productivity
- License: MIT
- Website: https://www.stirlingpdf.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/stirling-pdf/compose.yaml

## What it creates

- Stirling-PDF: on its own domain (`stirlingtools/stirling-pdf:3.6.0`)

Generated for it: STIRLING_ADMIN_PASSWORD.

## The first sign-in

admin with STIRLING_ADMIN_PASSWORD. The account is made on the first start only, so change the password, and add other users, in its settings. It wants about 4 GB of memory for OCR and office conversions.

## Start it

`servera add -t stirling-pdf`, or press + on a Servera dashboard and type Stirling-PDF.
