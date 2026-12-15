select
    sales_date,
    channel,
    region,
    currency,
    count(*) as row_count
from {{ ref('mart_daily_sales') }}
group by 1, 2, 3, 4
having count(*) > 1
