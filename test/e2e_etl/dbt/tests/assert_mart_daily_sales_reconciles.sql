with orders as (
    select
        count(*) as order_count,
        coalesce(sum(line_revenue), 0) as net_line_amount
    from {{ ref('fct_orders') }}
),
mart as (
    select
        coalesce(sum(order_count), 0) as order_count,
        coalesce(sum(net_line_amount), 0) as net_line_amount
    from {{ ref('mart_daily_sales') }}
)
select
    orders.order_count as fct_order_count,
    mart.order_count as mart_order_count,
    orders.net_line_amount as fct_net_line_amount,
    mart.net_line_amount as mart_net_line_amount
from orders
cross join mart
where orders.order_count <> mart.order_count
   or orders.net_line_amount <> mart.net_line_amount
