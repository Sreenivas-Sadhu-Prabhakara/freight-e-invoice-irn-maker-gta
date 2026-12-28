# Freight E-Invoice IRN Maker (GTA)

Freight invoices for goods transport agencies, 3PLs and freight forwarders in India: GST on each line under SAC 9965/9967 with the GTA reverse charge worked out, a check of whether the invoice needs an IRN at all, the IRP's e-invoice JSON, a check of the IRP's signed reply against the invoice, and a PDF with the IRN and the signed QR code.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, free open-source tools for micro and small businesses. Explainer: https://sreenivas-sadhu-prabhakara.github.io/freight-e-invoice-irn-maker-gta/

## What it does

- **GST per line.** GTA freight by road goes under reverse charge, one of the two forward-charge options, or an exemption, depending on your GTA declaration and who the recipient is. Other logistics services (handling, warehousing, forwarding) go under forward charge at the rate on the line. Place of supply decides IGST or CGST + SGST.
- **IRN applicability.** Checks four things in order: the buyer is registered (e-invoicing is B2B only), the invoice is not a bill of supply, the business is not a GTA (GTAs are exempt), and turnover is above the threshold.
- **IRP file.** JSON in the IRP's e-invoice schema: version 1.1 for documents dated up to 31 December 2026, 1.2 from 1 January 2027. `RegRev` is `Y` under reverse charge. Credit and debit notes carry the original invoice. The IRP's document-number rule is checked before you upload.
- **Signed reply check.** You paste the IRP's reply, bare or wrapped by a GSP. The tool decodes the signed QR and compares every field the IRP certified with the invoice. If the IRP public key is on file, it also verifies the RS256 signature. It then keeps the IRN, the Ack No and the QR, and locks the invoice.
- **PDF.** An A4 invoice with the IRN, the acknowledgement, the QR code (drawn by the tool's own encoder), the reverse-charge declaration and the amount in words in the Indian system.
- **Register rules.** One number per document type per financial year. No edits after an IRN. A cancelled IRN's number is never reused. Cancellation is recorded only inside the IRP's window.

## Who it's for

GTAs, 3PLs and freight forwarders who bill registered businesses. Typically their billing tool cannot handle GTA reverse charge or the e-invoice schema, or they have crossed the e-invoice turnover threshold.

## The named rules it implements

| Rule | What the tool does with it | Figure (editable, "check current rules") |
|---|---|---|
| Rule 48(4) CGST Rules; Notification 10/2023–Central Tax | IRN mandatory for B2B when turnover in any FY since 2017-18 exceeds the threshold | ₹5 crore |
| Notification 13/2020–Central Tax, as amended | A GTA moving goods by road in a goods carriage is exempt from e-invoicing; IRN shown as optional | — |
| IRP reporting time limit (GSTN advisories) | Warns when an invoice is older than the limit for taxpayers at or above the turnover | 30 days, ₹10 crore |
| Notification 13/2017–Central Tax (Rate), as amended; s. 9(3) CGST Act | GTA reverse charge when the GTA has not opted and the recipient is a factory (registered under the Factories Act, 1948, which the OSH Code, 2020 replaced on 21 November 2025), society, co-operative, GST-registered person, body corporate, partnership/AOP or casual taxable person | 5% |
| Notification 11/2017–Central Tax (Rate), as amended | GTA forward-charge options: lower rate without ITC, higher rate with ITC. The higher rate is picked by the date of supply. Source: [GST Council FAQ, September 2025, Q60](https://gstcouncil.gov.in/sites/default/files/2025-09/faq.pdf) | 5%; 18% from 22 September 2025, 12% up to 21 September 2025 |
| Notification 12/2017–Central Tax (Rate), as amended | GTA service to an unregistered person outside the list is exempt; exempt goods (agricultural produce, milk/salt/food grain, organic manure, newspapers, relief, defence) | — |
| [Notification 04/2022–Central Tax (Rate)](https://gstcouncil.gov.in/sites/default/files/2024-05/04_2022-ctr-eng_1.pdf), para (A)(f), 13 July 2022 | The small-consignment exemptions ended. They are offered only for supplies up to 17 July 2022, and refused from 18 July 2022 | ₹1,500 per carriage, ₹750 per consignee, old supplies only |
| [Notification 07/2026–Central Tax (Rate)](https://www.caalley.com/gst26/cgst-rate-notification-07.pdf), para (a)(iii), 27 October 2026 | From 1 November 2026 the exemption for unregistered customers does not cover goods sold through an e-commerce operator. The tool asks, and taxes that freight under forward charge at your GTA rate, as [this practitioner's note](https://a2ztaxcorp.net/?p=41047) also reads it. No official example was found | 5%, or 18% if you opted for it |
| [Notification 06/2026–Central Tax (Rate)](https://www.caalley.com/gst26/cgst-rate-notification-06.pdf), para (a)(iv), 27 October 2026 | Delivery services for goods sold through an e-commerce operator have one rate, with no 18% option. The tool bills GTA freight only, and says this beside an 18% charge on such goods | 5% without credit, from 1 November 2026 |
| Section 12(8) IGST Act | Place of supply is the recipient's location if registered, otherwise where the goods are handed over | — |
| FORM GST INV-01, e-invoice schema; [Notification 05/2026–Central Tax](https://taxguru.in/wp-content/uploads/2026/10/central-tax-notification-no-05-2026-gst-rules-amended-for-2026-27.pdf), para 67 | JSON payload, version by document date; document number of up to 16 characters `[A-Z1-9][A-Z0-9/-]*`; IRN unique per GSTIN, FY, document type and number | 1.2 from 1 January 2027, 1.1 before |
| IRP cancellation | Records a cancellation (reason codes 1–4, remark) only inside the window; afterwards it points you to a credit note | 24 hours |

SAC suggestions are 996511 (road transport of goods), 996791 (GTA services for road transport), and the headings 9965 and 9967. Any services code beginning with 99 is accepted. A GTA line outside 9965/9967 gets a warning.

### Data files from before 22 December 2026

Earlier versions of this tool charged 12% whatever the date and still offered the small-consignment exemptions.

- Invoices already saved keep their amounts. Each now stores the GTA option and rates it was saved with, so changing a figure or the option no longer changes them.
- A saved figure of 12% is reported at the top of the screen with a button that takes the 18% rate. It is not changed for you. Until you take it, a new invoice at 12% dated from 22 September 2025 is refused.
- Saved invoices taxed by a rule that was not in force on their date are marked *Check tax* in the list, and each says what is wrong. Its PDF, while it has no IRN, prints a line "DRAFT - not to be issued" with the reason. Saving a draft again works it out at today's rules. For an invoice your customer already has, raise a credit note for all of it and issue a new one. [Section 34(3) of the CGST Act](https://www.advocatekhoj.com/library/bareacts/centralgstact/34.php) also provides a debit note for tax charged short, but this tool cannot make one for tax alone: it adds tax to every amount.
- If you had already typed 18% yourself, invoices dated up to 21 September 2025 show 18% as well, because the earlier version used one figure for every date. They keep it and are marked *Check tax*.
- A credit note takes the rate its original invoice was saved with, when that invoice is in the register under the number and date you type. When it is not, the tool says so and uses the rate for that date.

## Install and run

Go 1.25 or later. The standard library is the only dependency.

```sh
go build -o freight-e-invoice-irn-maker-gta .
./freight-e-invoice-irn-maker-gta                       # http://127.0.0.1:8080/
./freight-e-invoice-irn-maker-gta -addr 127.0.0.1:8153 -data ~/freight-invoices.json
go test ./...
```

Start under **Business & settings**. Enter your GSTIN, address, business type, GTA tax option and highest aggregate turnover. Then create invoices.

Data is kept in one JSON file (the `-data` path). It is written atomically with owner-only permissions. The tool binds to loopback and makes **no outbound network call**: it has no IRP or GSP connection and no telemetry.

## Scope and accuracy (what it does not do)

- **It does not call the IRP.** You upload the file through your GSP, your ERP or the IRP's offline tool, and paste the reply back. Most deployments already hold GSP credentials elsewhere. A small tool holding them would be a liability.
- **Domestic B2B only.** No exports, SEZ supplies, deemed exports or B2C dynamic QR. No e-way bill generation. A sibling Open MSME tool covers e-way bills.
- **Reverse-charge totals.** Under reverse charge, the IRP file includes the tax in `TotItemVal` and `TotInvVal`, matching the IRP's arithmetic checks. The PDF shows the amount payable to the GTA without it. Confirm your GSP's treatment.
- **Signature checking is opt-in.** Without the IRP's public key on file, the tool checks content but not the signature, and records that it did not verify the signature. Get the key from the IRP portal.
- **Date of supply.** The tool goes by the document date, or the original invoice's date on a credit or debit note. Where the service, the invoice and the payment fall on both sides of a rate change, [section 14 of the CGST Act](https://www.advocatekhoj.com/library/bareacts/centralgstact/14.php) can point to the other rate. Ask your adviser.
- **Schema version 1.2.** No portal notice was found that says whether version 1.1 is still accepted after 31 December 2026. If the IRP refuses a file, check its notes and change the date under Settings.
- **Deliveries through an e-commerce operator.** Where a delivery service is supplied *through* the operator by someone not liable to register, the operator pays the GST (Notification 09/2026–Central Tax (Rate)). The tool assumes you are registered and pay it yourself.
- **Your own purchases.** From 1 January 2027 a business already in the e-invoice net must also get an IRN for its self-invoices on reverse-charge purchases from unregistered persons and on imports of services. This tool makes sales invoices only.
- **Mixed invoices.** Whether the GTA e-invoicing exemption covers non-GTA lines on the same invoice is left to your adviser. The tool flags such invoices.
- **No rounding off.** Tax is rounded half up to the paisa on each line, and each of CGST and SGST is rounded separately. `RndOffAmt` is 0.
- **Judgement calls made in this build:**
  - The GTA forward-charge option is a business setting, not a per-invoice choice, because the declaration is made for the year.
  - The reporting-window check uses the same turnover field as the threshold.
  - Amounts are entered as taxable value; there is no quantity × rate.
- Rates, thresholds and time limits change by notification. Each is a figure under Settings marked *check current rules*, and the tool follows your figure. This is a billing aid, not tax advice.

## Layout

`internal/einv` holds the tax decision, applicability, IRP payload, signed-reply checks and register, all pure logic. `internal/qr` is a QR encoder, tested module for module against a reference encoder. `internal/pdf` is a minimal PDF writer. `server.go` and `store.go` hold the local API and the JSON file, `web/` the interface, and `docs/` the explainer site.

MIT licensed.
