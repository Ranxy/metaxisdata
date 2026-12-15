select
    order_id,
    order_no,
    customer_id,
    sales_rep_id,
    order_ts,
    order_date,
    status,
    channel,
    currency,
    item_count,
    gross_amount,
    discount_amount,
    shipping_fee,
    tax_amount,
    net_amount
from {{ source('e2e_ods', 'orders') }}
