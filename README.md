# Catalogue Drift

Catalogue Drift helps you check a shop after a migration or redesign. Capture the old and new product pages, pair them by a unique SKU, GTIN or URL, and see which lines of text appeared or disappeared. You can compare two different sites, two dates on the same site, or a Firecrawl capture with an Ollama capture.

## Get started

1. Download the Windows or Linux x86-64 executable from [Releases](https://github.com/shentharo/CatalogueDrift/releases/latest). Put it in its own writable folder. On Linux, run `chmod +x catalogue-drift-linux-amd64` first.
2. Launch the executable. It opens a local browser window and prints the address in the terminal. Keep the terminal open while using the app.
3. Enter the old page URL. Choose **Firecrawl** or **Ollama**, fill in the provider settings and capture the page. Repeat for the new URL.
4. Select the earlier and later captures. When both sides have a unique matching identifier, the app suggests a pair. When the identifiers, URL and wording all change, choose the corresponding page manually. Orange highlights removed lines and green highlights additions.

## Choose a capture method

| Method | What happens | What you need |
| --- | --- | --- |
| Firecrawl | Sends the URL to the Firecrawl scrape API and saves the returned HTML and Markdown. | Your own Firecrawl API key. Enter it in the form or set FIRECRAWL_API_KEY before launch. Requests use your provider credits. |
| Ollama | Downloads the page directly, saves the HTML, then sends up to 8,000 characters of readable text to your chosen model for product field extraction. | A running Ollama server and an installed model tag. Pages that require JavaScript rendering may have little readable text. |

Catalogue Drift is free under the MIT license. Local Ollama capture works independently of Firecrawl. Capture only sites you own or have permission to access.

## Use an AMD Strix Halo machine for inference

Run Ollama on the Strix Halo machine and install a model, for example with `ollama pull qwen2.5:1.5b`. If Catalogue Drift runs on the same machine, enter `http://localhost:11434` in **Ollama server**. If it runs on another computer, use the Ollama server's reachable address on your trusted network. Enter the exact installed tag in **Model tag** and capture one product page. A completed capture shows the provider, model and any extracted fields.

You can set OLLAMA_HOST and DRIFT_MODEL before launching Catalogue Drift to prefill these fields. Inference and accelerator selection are handled by Ollama. The release was tested with a live Ollama model on an NVIDIA host. Strix Halo hardware acceleration has not been independently verified.

## Category scope and recovery

Choose **Forward-only category listings** and supply a direct category URL such as `/collections/lamps`. The app follows recognized child-category cards and forward pagination, keeps category filters, and stops at your limit of 1–25 listing pages. Product detail pages can be captured separately. Sites with other navigation patterns may yield only the starting listing.

Each successful page is saved separately. If a later page fails, earlier captures remain available after restart. If Ollama goes offline after the HTML was fetched, select the partial capture and choose **Retry extraction** to reuse the saved HTML. A failed Firecrawl request with no returned page has no new content to save. Starting another category run begins at the supplied URL.

## Storage and source

The executable creates a Data folder beside itself. Saved pages contains JSON captures, and Database contains the local comparison index. Close the app and copy the whole Data folder to back up or move your work. API keys entered in the form are used for the request and are excluded from capture files.

Run with `-data PATH` to choose another data directory or `-no-browser` to print the local address. The app listens on loopback. To build from source with Go 1.26 or later, run `go test ./...` followed by `go build -trimpath -o catalogue-drift .`.
