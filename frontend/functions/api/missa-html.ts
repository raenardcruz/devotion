import {
  parseDateArg,
  fetchMissa,
  parseMissaHtml,
  buildHtmlDocument
} from '../../src/utils/missa';

interface EventContext {
  request: Request;
  params: Record<string, string | string[]>;
  env?: {
    DIVINUM_API_BASE_URL?: string;
    VITE_API_BASE_URL?: string;
  };
}

function escapeHtml(input: string): string {
  return input
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

export async function onRequestGet(context: EventContext): Promise<Response> {
  const url = new URL(context.request.url);
  const dateParam = url.searchParams.get('date') || 'today';
  const autoPrint = url.searchParams.get('print') === 'true' || url.searchParams.get('download') === 'true';

  let parsedDate: { divinumDate: string; isoDate: string };
  try {
    parsedDate = parseDateArg(dateParam);
  } catch (err: any) {
    const errorHtml = `<!DOCTYPE html>
<html>
<head><meta charset="utf-8"><title>Invalid Date - Sancta Missa</title></head>
<body style="font-family: serif; max-width: 600px; margin: 4rem auto; padding: 2rem; text-align: center; color: #1A1715;">
  <h1 style="color: #8C1D24; font-size: 1.5rem;">Invalid Liturgical Date</h1>
  <p>${escapeHtml(err.message || 'Use MM-DD-YYYY or YYYY-MM-DD.')}</p>
  <a href="javascript:history.back()" style="color: #8C1D24;">← Return to Daily Readings</a>
</body>
</html>`;
    return new Response(errorHtml, {
      status: 400,
      headers: {
        'Content-Type': 'text/html; charset=utf-8',
        'Access-Control-Allow-Origin': '*'
      }
    });
  }

  try {
    const { divinumDate, isoDate } = parsedDate;
    const apiBaseUrl = context.env?.DIVINUM_API_BASE_URL || context.env?.VITE_API_BASE_URL;
    const rawMissaHtml = await fetchMissa(divinumDate, apiBaseUrl);
    const parsed = parseMissaHtml(rawMissaHtml);

    const formattedDate = new Date(`${isoDate}T12:00:00`).toLocaleDateString('en-US', {
      weekday: 'long',
      year: 'numeric',
      month: 'long',
      day: 'numeric'
    });

    const fullHtml = buildHtmlDocument({
      feast: parsed.feast,
      commemoration: parsed.commemoration,
      rubricsVersion: parsed.rubricsVersion,
      items: parsed.items,
      dateStr: formattedDate,
      autoPrint
    });

    return new Response(fullHtml, {
      status: 200,
      headers: {
        'Content-Type': 'text/html; charset=utf-8',
        'Access-Control-Allow-Origin': '*',
        'Cache-Control': 'public, max-age=86400, s-maxage=86400'
      }
    });
  } catch (err: any) {
    console.error('[missa-html error]:', err);
    const errorHtml = `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>Liturgy Error - Sancta Missa</title>
  <style>
    body { font-family: serif; max-width: 600px; margin: 4rem auto; padding: 2rem; text-align: center; color: #1A1715; }
    h1 { color: #8C1D24; font-size: 1.5rem; }
    p { font-size: 0.95rem; color: #555; }
    a { display: inline-block; margin: 1.5rem 0.5rem 0; color: #8C1D24; font-weight: bold; text-decoration: none; border: 1px solid #C5A059; padding: 0.5rem 1rem; border-radius: 8px; }
  </style>
</head>
<body>
  <h1>☦ Sancta Missa Retrieval Error ☦</h1>
  <p>Unable to retrieve liturgical text for date: <strong>${escapeHtml(dateParam)}</strong></p>
  <p>${escapeHtml(err.message || 'Unknown error occurred while connecting to Divinum Officium.')}</p>
  <a href="javascript:history.back()">← Return to Daily Readings</a>
  <a href="https://www.divinumofficium.com/cgi-bin/missa/missa.pl" target="_blank" rel="noopener">Open Divinum Officium →</a>
</body>
</html>`;

    // Return 503 (not 502) so Cloudflare preserves this custom HTML error response
    return new Response(errorHtml, {
      status: 503,
      headers: {
        'Content-Type': 'text/html; charset=utf-8',
        'Access-Control-Allow-Origin': '*'
      }
    });
  }
}
