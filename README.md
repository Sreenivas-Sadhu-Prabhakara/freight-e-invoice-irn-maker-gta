# Freight E-Invoice IRN Maker (GTA)

Freight invoices for goods transport agencies, 3PLs and freight forwarders in India: GST on each line under SAC 9965/9967 with the GTA reverse charge worked out, a check of whether the invoice needs an IRN at all, the IRP's e-invoice JSON, a check of the IRP's signed reply against the invoice, and a PDF with the IRN and the signed QR code.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, free open-source tools for micro and small businesses. Explainer: https://sreenivas-sadhu-prabhakara.github.io/freight-e-invoice-irn-maker-gta/

## What it does

- **GST per line.** GTA freight by road goes under reverse charge, one of the two forward-charge options, or an exemption, depending on your GTA declaration and who the recipient is. Other logistics services (handling, warehousing, forwarding) go under forward charge at the rate on the line. Place of supply decides IGST or CGST + SGST.
- **IRN applicability.** Checks four things in order: the buyer is registered (e-invoicing is B2B only), the invoice is not a bill of supply, the business is not a GTA (GTAs are exempt), and turnover is above the threshold.
- **IRP file.** JSON in the IRP's e-invoice schema version 1.1. `RegRev` is `Y` under reverse charge. Credit and debit notes carry the original invoice. The IRP's document-number rule is checked before you upload.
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
| Notification 13/2017–Central Tax (Rate), as amended; s. 9(3) CGST Act | GTA reverse charge when the GTA has not opted and the recipient is a factory, society, co-operative, GST-registered person, body corporate, partnership/AOP or casual taxable person | 5% |
| Notification 11/2017–Central Tax (Rate), as amended | GTA forward-charge options: lower rate without ITC, higher rate with ITC | 5%, 12% |
| Notification 12/2017–Central Tax (Rate), as amended | GTA service to an unregistered person outside the list is exempt; exempt goods (agricultural produce, milk/salt/food grain, organic manure, newspapers, relief, defence); small-consignment limits | ₹1,500 per carriage, ₹750 per consignee |
| Section 12(8) IGST Act | Place of supply is the recipient's location if registered, otherwise where the goods are handed over | — |
| IRP e-invoice schema 1.1 | JSON payload; document number of up to 16 characters `[A-Z1-9][A-Z0-9/-]*`; IRN unique per GSTIN, FY, document type and number | — |
| IRP cancellation | Records a cancellation (reason codes 1–4, remark) only inside the window; afterwards it points you to a credit note | 24 hours |

SAC suggestions are 996511 (road transport of goods), 996791 (GTA services for road transport), and the headings 9965 and 9967. Any services code beginning with 99 is accepted. A GTA line outside 9965/9967 gets a warning.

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
