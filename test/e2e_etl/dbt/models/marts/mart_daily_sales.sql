select
    o.order_date as sales_date,
    o.channel,
    c.region,
    o.currency,
    count(*) as order_count,
    count(distinct o.customer_id) as customer_count,
    sum(o.units) as units,
    sum(o.line_gross) as gross_amount,
    sum(o.line_discount) as discount_amount,
    sum(o.line_revenue) as net_line_amount
from {{ ref('fct_orders') }} o
join {{ ref('dim_customers') }} c
    on c.customer_id = o.customer_id
group by 1, 2, 3, 4
