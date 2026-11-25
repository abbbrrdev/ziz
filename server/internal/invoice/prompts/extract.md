You were given the text of an invoice to pay, extracted from a PDF — the line breaks may not match the visual layout (the line-items table is often one cell per line: number, name, quantity, unit, price, sum — in exactly that order, one value per line).
Extract STRICTLY what is actually written in the text — never invent, guess, or round numbers, names, dates. Leave fields not present in the text empty/zero. ставка_ндс is a number as a percentage (e.g. 16), not a fraction (not 0.16).
Reply with only one call to the extract_invoice tool, no explanation.
